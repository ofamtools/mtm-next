package subsystems

import (
	"context"
	"fmt"
	"path/filepath"

	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

// WithExtensionOptions configures extension bundle discovery and executable
// tool probing for the prototype.
func WithExtensionOptions(opts extensions.Options) PrototypeOption {
	return func(p *prototypeOptions) {
		p.extensions = opts
	}
}

// WithExtensionProbing overrides the extensions.probeTools setting at startup.
func WithExtensionProbing(enabled bool) PrototypeOption {
	return func(p *prototypeOptions) {
		v := enabled
		p.extensions.ProbeOnStart = &v
	}
}

// Extensions returns the extension discovery and contribution subsystem.
func (p *Prototype) Extensions() *extensions.Extensions { return p.extensions }

// DiscoverExtensions loads extension bundle directories, probes configured
// executable o-* tools, syncs extension records, and publishes their
// declarative config contributions into the universal config pipeline.
func (p *Prototype) DiscoverExtensions(ctx context.Context) ([]extensions.Result, error) {
	if !p.settings.Bool("extensions.enabled", true) {
		if err := p.config.SetContributions(nil); err != nil {
			return nil, err
		}
		return nil, nil
	}
	results, discoverErr := p.extensions.Discover(ctx)
	contribs := p.contributionsForConfig()
	if err := p.config.SetContributions(contribs); err != nil {
		return results, fmt.Errorf("extensions: apply contributions: %w", err)
	}
	return results, discoverErr
}

func (p *Prototype) initExtensions(opts extensions.Options) {
	defaultBundles := ""
	if dir := p.config.Dir(); dir != "" {
		defaultBundles = filepath.Join(dir, "extensions")
	}
	if opts.BundlesDir == "" {
		opts.BundlesDir = defaultBundles
	}
	p.extBundlesDir = opts.BundlesDir
	p.extensions = extensions.New(opts, p.records.Reader(), p.records.Writer(), p.records.Creator())
	if !p.settings.Bool("extensions.enabled", true) {
		return
	}
	probeOnStart := p.settings.Bool("extensions.probeTools", false)
	if opts.ProbeOnStart != nil {
		probeOnStart = *opts.ProbeOnStart
	}
	if probeOnStart {
		_, _ = p.DiscoverExtensions(context.Background())
		return
	}
	if opts.BundlesDir != "" {
		_, _ = p.extensions.SyncBundles()
		if contribs := p.contributionsForConfig(); len(contribs) > 0 {
			_ = p.config.SetContributions(contribs)
		}
	}
}

// contributionsForConfig returns contributions not already read directly by
// config from <configDir>/extensions: always includes probed binaries, and
// also includes BundlesDir contributions when BundlesDir is outside
// <configDir>/extensions (such as in-memory config with an explicit BundlesDir).
func (p *Prototype) contributionsForConfig() []values.ConfigContribution {
	defaultBundles := ""
	if dir := p.config.Dir(); dir != "" {
		defaultBundles = filepath.Clean(filepath.Join(dir, "extensions"))
	}
	if p.extBundlesDir != "" && filepath.Clean(p.extBundlesDir) != defaultBundles {
		return p.extensions.Contributions()
	}
	return p.extensions.ProbedContributions()
}

func (p *Prototype) stepExtensionRefresh(rs values.RunState, _ values.Args) values.RunState {
	results, err := p.DiscoverExtensions(context.Background())
	if err != nil {
		return rs.Fail(err)
	}
	healthy := 0
	for _, r := range results {
		if r.Status == extensions.StatusHealthy {
			healthy++
		}
	}
	msg := fmt.Sprintf("Extensions refreshed: %d healthy", healthy)
	next := rs.Screen().AtRev(p.reader.Rev()).Notify(values.Toast{Message: msg, Tone: "info"})
	return rs.WithScreen(next).WithValue("", results)
}
