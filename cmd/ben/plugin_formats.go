package main

import (
	"fmt"
	"io"

	"hop.top/ben/internal/plugin"
	"hop.top/kit/go/console/output"
)

// pluginFormatter exposes a ben-reporter-<name> binary as a --format value
// so kit's root --format validation accepts it. `ben run` renders through
// the plugin itself; Render is only reached if a command other than run
// is given a plugin format.
type pluginFormatter struct{ name string }

func (p pluginFormatter) Key() string                  { return p.name }
func (p pluginFormatter) Extensions() []string         { return nil }
func (p pluginFormatter) Options() []output.OptionSpec { return nil }
func (p pluginFormatter) Render(io.Writer, any, output.Options, []string) error {
	return fmt.Errorf("reporter plugin %q renders `ben run` results only", p.name)
}

// registerPluginFormats registers every PATH-discovered reporter plugin
// as an output format.
func registerPluginFormats() {
	for _, name := range plugin.DiscoverReporters() {
		if _, ok := output.Default.Lookup(name); ok {
			continue
		}
		output.Default.Register(pluginFormatter{name: name})
	}
}
