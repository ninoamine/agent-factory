package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/usage"
)

const (
	usageTimeout    = 10 * time.Second // PROV-49
	maxUsageBody    = 1 << 20          // PROV-50
	maxResetSeconds = 253402300799     // end of year 9999 (PROV-52)
	maxNumberLen    = 100
)

var _ usage.Endpoints = (*Registry)(nil)

type usageFetcher interface {
	FetchUsage(ctx context.Context, spec configuration.UsageSpec) (usage.EndpointData, error)
}

// FetchUsage implements usage.Endpoints with the provider's adapter (PROV-10).
func (r *Registry) FetchUsage(ctx context.Context, provider string, spec configuration.UsageSpec) (usage.EndpointData, error) {
	a, _ := r.Executor(provider)
	f, ok := a.(usageFetcher)
	if !ok {
		return usage.EndpointData{}, errors.New("cannot read it: the provider has no adapter")
	}
	return f.FetchUsage(ctx, spec)
}

func (a *anthropicAdapter) FetchUsage(ctx context.Context, spec configuration.UsageSpec) (usage.EndpointData, error) {
	return a.fetchUsage(ctx, spec, a.headers)
}

func (a *openaiAdapter) FetchUsage(ctx context.Context, spec configuration.UsageSpec) (usage.EndpointData, error) {
	return a.fetchUsage(ctx, spec, a.headers)
}

func (a *ollamaAdapter) FetchUsage(ctx context.Context, spec configuration.UsageSpec) (usage.EndpointData, error) {
	return a.fetchUsage(ctx, spec, a.headers)
}

// fetchUsage makes the one GET of PROV-48. No error holds text of the body.
func (b *base) fetchUsage(parent context.Context, spec configuration.UsageSpec, setHeaders func(*http.Request)) (usage.EndpointData, error) {
	var none usage.EndpointData
	limit := b.usageLimit
	if limit <= 0 {
		limit = usageTimeout
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	failed := func(err error) error {
		switch {
		case parent.Err() != nil:
			return parent.Err()
		case ctx.Err() != nil:
			return fmt.Errorf("no complete answer within %ds", int(usageTimeout/time.Second))
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("cannot read it: %s", cut(b.scrub(oneLine(err.Error())), maxProviderMsg))
	}
	root, err := url.Parse(b.baseURL)
	if err != nil {
		return none, errors.New("cannot read it: invalid baseUrl")
	}
	target := (&url.URL{Scheme: root.Scheme, User: root.User, Host: root.Host}).String() + spec.Path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return none, errors.New("cannot read it: invalid request")
	}
	req.Header.Set("User-Agent", "agent-factory/"+b.version) // PROV-18
	setHeaders(req)
	// The client never follows a redirect (PROV-19). It still parses Location,
	// and would report server text for a bad one, so drop the header.
	client := *b.client
	client.Transport = noLocation{client.Transport}
	resp, err := client.Do(req)
	if err != nil {
		return none, failed(err)
	}
	defer resp.Body.Close()
	switch code := resp.StatusCode; {
	case code >= 300 && code < 400:
		return none, fmt.Errorf("HTTP %d (redirects are not followed)", code)
	case !ok2xx(code):
		return none, fmt.Errorf("HTTP %d", code)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxUsageBody+1))
	if err != nil {
		return none, failed(err)
	}
	if len(raw) > maxUsageBody {
		return none, errors.New("answer larger than 1 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if dec.Decode(&doc) != nil {
		return none, errors.New("answer is not valid JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return none, errors.New("answer is not valid JSON")
	}
	return readUsage(doc, spec)
}

// noLocation removes Location from redirect responses.
type noLocation struct{ next http.RoundTripper }

func (t noLocation) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(r)
	if err == nil && resp.StatusCode >= 300 && resp.StatusCode < 400 {
		resp.Header.Del("Location")
	}
	return resp, err
}

// readUsage applies the mappings to the answer (PROV-52, PROV-53).
func readUsage(doc any, spec configuration.UsageSpec) (usage.EndpointData, error) {
	var out usage.EndpointData
	anyFound := false
	for _, m := range spec.Mappings {
		var md usage.MappingData
		var list []any
		switch {
		case m.Items != nil:
			v, state := follow(doc, *m.Items)
			if state == usage.Present {
				list, md.Found = v.([]any)
			}
		default:
			md.Found = true
			var ok bool
			if list, ok = doc.([]any); !ok {
				list = []any{doc}
			}
		}
		for _, element := range list {
			item := usage.Item{}
			for field, path := range m.Fields {
				v, state := follow(element, path)
				if state == usage.Present {
					item[field] = readValue(field, v)
				} else {
					item[field] = usage.Value{State: state}
				}
			}
			md.Items = append(md.Items, item)
		}
		anyFound = anyFound || md.Found
		out.Mappings = append(out.Mappings, md)
	}
	if !anyFound {
		return usage.EndpointData{}, errors.New("no list at mappings[0].items")
	}
	return out, nil
}

// follow walks a dotted path (CFG-20). An absent key or a null is missing;
// anything but an object on the way is a wrong type.
func follow(v any, path string) (any, usage.ValueState) {
	for _, name := range strings.Split(path, ".") {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, usage.WrongType
		}
		if v = obj[name]; v == nil {
			return nil, usage.Missing
		}
	}
	return v, usage.Present
}

// readValue checks the type the field accepts (PROV-52).
func readValue(field string, v any) usage.Value {
	wrong := usage.Value{State: usage.WrongType}
	switch field {
	case configuration.FieldModel:
		if s, ok := v.(string); ok && s != "" {
			return usage.Value{State: usage.Present, Text: s}
		}
	case configuration.FieldResetAt:
		if s, ok := v.(string); ok {
			if at, err := time.Parse(time.RFC3339, s); err == nil {
				return usage.Value{State: usage.Present, Time: at}
			}
		} else if n, ok := whole(v); ok && n <= maxResetSeconds {
			return usage.Value{State: usage.Present, Time: time.Unix(n, 0)}
		}
	default:
		if n, ok := whole(v); ok {
			return usage.Value{State: usage.Present, Count: n}
		}
	}
	return wrong
}

// whole reads a JSON number that is whole, not negative and fits an int64. It
// is exact; very long numbers and huge exponents are refused, not expanded.
func whole(v any) (int64, bool) {
	num, ok := v.(json.Number)
	if !ok || len(num) > maxNumberLen {
		return 0, false
	}
	if i := strings.IndexAny(string(num), "eE"); i >= 0 {
		if exp, err := strconv.Atoi(string(num[i+1:])); err != nil || exp > maxNumberLen || exp < -maxNumberLen {
			return 0, false
		}
	}
	r, ok := new(big.Rat).SetString(string(num))
	if !ok || !r.IsInt() || r.Sign() < 0 || !r.Num().IsInt64() {
		return 0, false
	}
	return r.Num().Int64(), true
}
