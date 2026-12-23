// Package plugintools gives agents tools for Vantaloom's own plugins: look one up in the market, ask the user to
// install it, and load, call and read the log of one they are writing.
package plugintools

import (
	"net/http"

	"vantaloom.dev/proto/gen/vantaloom/harness/v1/harnessv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/plugin_market/v1/plugin_marketv1connect"
	"vantaloom.dev/sdk/go/plugin"
	"vantaloom.dev/sdk/go/transport"
)

// Mount starts builtin.agent-plugins.
func Mount(env plugin.RuntimeEnv, _ *plugin.Scope, mux *http.ServeMux) error {
	path, h := harnessv1connect.NewHarnessCapabilityServiceHandler(newTools(env), transport.DefaultHandlerOptions()...)
	mux.Handle(path, h)
	return nil
}

func newTools(env plugin.RuntimeEnv) *Tools {
	copts := transport.DefaultConnectOptions()
	return &Tools{
		gate:      harnessv1connect.NewHarnessServiceClient(env.CapabilityClient("harness"), env.KernelURL, copts...),
		market:    plugin_marketv1connect.NewPluginMarketServiceClient(env.CapabilityClient("plugin-market"), env.KernelURL, copts...),
		plugins:   env.KernelTransportClient(),
		processes: env.KernelProcessClient(),
		clientFor: env.CapabilityClient,
		kernelURL: env.KernelURL,
		nodeID:    env.EffectiveNodeID(),
	}
}
