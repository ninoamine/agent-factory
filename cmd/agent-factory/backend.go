package main

import (
	"context"
	"fmt"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/metadata"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/app/sdd"
	"github.com/ninoamine/agent-factory/internal/app/strategies"
	"github.com/ninoamine/agent-factory/internal/app/usage"
	"github.com/ninoamine/agent-factory/internal/cli"
)

// backend wires the application services to the screen (cli.Backend).
// It only connects them; the logic stays in the application layer (ARCH-3).
type backend struct {
	dir      string
	reader   configuration.FileReader
	metadata metadata.Service
	exec     execution.Service
	history  *history.Service
	suggest  strategies.Service
	usage    *usage.Service // nil in tests that do not use it
	// registry builds the provider adapters from a configuration (PROV-10); may be nil in tests.
	registry interface{ Configure(configuration.Config) }

	manager *configuration.Manager
	sdd     *sdd.Service // the /sdd workflow (SDD); nil in tests that do not use it
}

// Load loads the configuration, generates metadata if absent, and builds the
// manager that owns the active configuration (CFG, META-9).
func (b *backend) Load(ctx context.Context) (cli.Startup, error) {
	res, err := configuration.Load(ctx, b.reader, b.dir)
	if err != nil {
		return cli.Startup{}, err
	}
	b.configure(res.Config)
	s := cli.Startup{Warnings: res.Warnings, Problems: res.Problems, Summary: res.Config.Summary()}
	mres, _, err := b.metadata.GenerateIfAbsent(ctx, res.Config)
	if err != nil {
		s.MetadataWarnings = append(s.MetadataWarnings, fmt.Sprintf("could not generate %s: %v", configuration.MetadataFileName, err))
	} else {
		s.MetadataWarnings = append(s.MetadataWarnings, mres.Warnings...)
	}
	b.manager = configuration.NewManager(b.reader, b.regenerator(), res.Config)
	return s, nil
}

func (b *backend) configure(cfg configuration.Config) {
	if b.registry != nil {
		b.registry.Configure(cfg)
	}
}

// regenerator builds the adapters of the new configuration before metadata is
// fetched with them (PROV-10). If regeneration fails, the previous
// configuration stays active, so its adapters are restored (REFRESH-3).
func (b *backend) regenerator() configuration.MetadataRegenerator {
	regen := b.metadata.Regenerator()
	return func(ctx context.Context, cfg configuration.Config) ([]string, error) {
		b.configure(cfg)
		warns, err := regen(ctx, cfg)
		if err != nil {
			b.configure(b.manager.Active())
		}
		return warns, err
	}
}

func (b *backend) Config() configuration.Config { return b.manager.Active() }

func (b *backend) Route(input string) routing.Decision {
	return routing.Route(b.manager.Active(), input)
}

func (b *backend) Execute(ctx context.Context, d routing.Decision, out execution.Output) {
	if b.manager.Refreshing() { // REFRESH-11
		out.Error("routing requests are refused while /refresh is running")
		return
	}
	cfg, release := b.manager.BeginRequest() // REFRESH-9
	defer release()
	b.exec.Run(ctx, cfg, d, out)
}

func (b *backend) Suggest(ctx context.Context, args string) (string, error) {
	return b.suggest.Run(ctx, b.dir, args)
}

func (b *backend) Refresh(ctx context.Context) (configuration.RefreshOutcome, error) {
	if b.sdd != nil && b.sdd.Active() != "" { // REFRESH-10
		return configuration.RefreshOutcome{}, fmt.Errorf("/refresh is refused while /sdd %s is active", b.sdd.Active())
	}
	o, err := b.manager.Refresh(ctx)
	if err == nil && o.Applied && b.usage != nil {
		b.usage.Reset() // the key or provider may have changed (USAGE-13)
	}
	return o, err
}

// UsageCallsEndpoints reports whether /usage will call a usage endpoint
// (USAGE-20).
func (b *backend) UsageCallsEndpoints(args string) bool {
	return b.usage.CallsEndpoints(b.manager.Active(), args)
}

// Usage runs /usage on the active configuration (USAGE-1).
func (b *backend) Usage(ctx context.Context, args string) (usage.Report, error) {
	return b.usage.Command(ctx, b.manager.Active(), args)
}

func (b *backend) HistoryMutates(args string) bool { return history.Mutates(args) }

// History runs a /history command (HIST-5, HIST-6).
func (b *backend) History(ctx context.Context, args string) (cli.HistoryReply, error) {
	return b.history.Command(ctx, args)
}

func (b *backend) SDDKind(args string) string { return sdd.ModelSubcommand(args) }

// SDD runs a /sdd command (SDD-31). Model runs take the active configuration
// through the manager so /refresh waits for them (REFRESH-9).
func (b *backend) SDD(ctx context.Context, args string, out execution.Output) (cli.SDDReply, error) {
	if kind := sdd.ModelSubcommand(args); kind != "" && b.manager.Refreshing() { // REFRESH-11
		return cli.SDDReply{}, fmt.Errorf("/sdd %s is refused while /refresh is running", kind)
	}
	return b.sdd.Run(ctx, args, out)
}

// SDDAnswerRunsModel reports whether an approval answer calls a model (SDD-79,
// TUI-35). The prompt exists only when the sdd service is set.
func (b *backend) SDDAnswerRunsModel(line string) bool {
	return b.sdd != nil && b.sdd.AnswerRunsModel(line)
}

// SDDAnswers lists the answers the waiting proposal accepts (SDD-80, TUI-62).
func (b *backend) SDDAnswers() []string {
	if b.sdd == nil {
		return nil
	}
	return b.sdd.Answers()
}

func (b *backend) SDDAnswer(ctx context.Context, line string, out execution.Output) (cli.SDDReply, error) {
	return b.sdd.Answer(ctx, line, out)
}
