// Biebie Kube is the Kubernetes half of the biebie.net desktop family.
//
// This file wires the internal services together and holds nothing else. Each
// Wails service lives in its own service_*.go file beside it, and every rule
// lives in internal/... — the application layer only delegates. Kubernetes
// logic never reaches the frontend, and VPN logic never reaches this
// application at all.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	bctx "github.com/ncmink/biebie-protocol/context"

	"biebie-kube/internal/access"
	"biebie-kube/internal/ai"
	"biebie-kube/internal/argocd"
	"biebie-kube/internal/authoring"
	"biebie-kube/internal/autoimport"
	"biebie-kube/internal/certhealth"
	"biebie-kube/internal/cluster"
	"biebie-kube/internal/domain"
	"biebie-kube/internal/git"
	"biebie-kube/internal/gitops"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/kube"
	"biebie-kube/internal/kubeconfig"
	"biebie-kube/internal/logs"
	"biebie-kube/internal/manifest"
	"biebie-kube/internal/mcp"
	"biebie-kube/internal/mcp/bridge"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/remote"
	"biebie-kube/internal/policy"
	"biebie-kube/internal/portforward"
	"biebie-kube/internal/resources"
	"biebie-kube/internal/reveal"
	"biebie-kube/internal/store"
	"biebie-kube/internal/terminal"
	"biebie-kube/internal/views"
)

// appVersion is shown in Settings, sent as the Kubernetes user agent, and
// compared with GitHub Releases. Release builds stamp it with
// -X main.appVersion=…; a var is required so -X can replace it.
var appVersion = "0.2.24"

// buildRevision and buildModified are stamped by the Wails build tasks with
// -X because those tasks pass -buildvcs=false. Empty means not stamped, and
// MCP diagnostics then report "unknown".
var (
	buildRevision string
	buildModified string
)

// Events published to the frontend by the application layer itself. The
// per-domain events are declared by the packages that emit them.
const (
	// EventAccessChanged reports a customer network state change.
	EventAccessChanged = "access:changed"

	// EventOpenCluster asks the UI to navigate, after a handoff resolved.
	EventOpenCluster = "app:openCluster"

	// EventHandoffFailed reports a handoff that could not be honoured.
	EventHandoffFailed = "app:handoffFailed"

	// EventOpenSettings asks the UI to show preferences.
	EventOpenSettings = "app:openSettings"
)

// Core owns everything the services share.
//
// Wails v3 registers services rather than one binding object, and several of
// them need the same cluster manager and the same event channel. Rather than
// let each build its own, they are constructed once here and handed out.
type Core struct {
	store   *store.Store
	configs *kubeconfig.Service
	imports *autoimport.Service

	clusters *cluster.Manager
	access   *access.Client
	launcher *access.Launcher
	server   *access.Server

	accessCoord *accessCoordinator

	resources *resources.Service
	manifests *manifest.Service
	logs      *logs.Service
	terminals *terminal.Service
	forwards  *portforward.Service
	argocd    *argocd.Service
	gitops    *gitops.Service
	authoring *authoring.Service
	policy    *policy.Service
	incident  *incident.Service
	certhealth *certhealth.Service
	ai        *ai.Service
	views     *views.Repository

	mcp       *mcp.Service
	mcpBridge *bridge.Server

	// reveal shows a file in the platform's file manager. It is here rather
	// than inside a service because diagnosing a repository ends at a file in
	// ~/.ssh that this application will show and will not edit.
	reveal *reveal.Revealer
}

// NewCore constructs the application's services.
func NewCore() (*Core, error) {
	statePath, err := store.DefaultPath()
	if err != nil {
		return nil, err
	}
	st, err := store.Open(statePath)
	if err != nil {
		return nil, err
	}

	core := &Core{store: st}
	core.views = views.NewRepository(st)
	core.configs = kubeconfig.NewService(st, filepath.Join(filepath.Dir(statePath), "kubeconfigs"))

	accessClient, err := access.NewClient()
	if err != nil {
		return nil, err
	}
	core.access = accessClient
	core.launcher = access.NewLauncher()
	core.accessCoord = newAccessCoordinator()
	core.reveal = reveal.New()

	events := emitter{}

	clusters := cluster.NewRepository(st)
	core.imports = autoimport.NewService(core.configs, clusters, st)

	core.clusters = cluster.NewManager(
		clusters,
		core.configs,
		kube.NewFactory(appVersion),
		accessClient,
		events,
	)

	core.resources = resources.NewService(core.clusters, events)

	// The manager reports that a watch fired; the resource service is what
	// knows which table that changes and what to send for it.
	core.clusters.OnResources(core.resources.OnResourceChange)

	core.logs = logs.NewService(core.clusters, events)
	core.terminals = terminal.NewService(core.clusters, events)
	core.forwards = portforward.NewService(core.clusters, events)

	core.clusters.OnAuthFailure(func(clusterID string) {
		core.forwards.StopCluster(clusterID)
		core.terminals.CloseCluster(clusterID)
		core.resources.Forget(clusterID)
		if core.mcp != nil {
			core.mcp.RevokeCluster(clusterID, "")
		}
	})

	core.policy = policy.NewService(
		clusters,
		core.clusters,
		func(clusterID string) {
			core.forwards.StopCluster(clusterID)
			core.terminals.CloseCluster(clusterID)
		},
		func(p domain.OperationPolicy) { emit(policy.EventPolicyChanged, p) },
	)
	core.certhealth = certhealth.NewService(core.clusters, st)
	core.incident = incident.NewService(core.clusters, core.resources, core.certhealth)
	core.ai = ai.NewService(st, core.resources, core.incident, events)

	// Opening the Argo CD UI is a port forward like any other, so the Argo CD
	// service borrows the one that already owns them rather than dialling a
	// tunnel the port-forward panel would know nothing about.
	core.argocd = argocd.NewService(core.clusters, core.forwards)

	// The manifest editor is built after Argo CD rather than before it because
	// it asks the same ownership question the create path does. Editing an
	// object whose desired state is in a repository and creating one in a
	// namespace a repository owns are the same rule, and a manifest service
	// with nothing to ask would answer it differently.
	core.manifests = manifest.NewService(core.clusters, core.resources, core.argocd)

	// Repository mirrors live in the cache directory rather than beside
	// data.json: they are large, they rebuild themselves from the remote, and
	// a person who deletes them loses only the speed of the next read. A
	// machine that will not name a cache directory gets a service that keeps
	// answering ownership and declines to search, which is one fewer feature
	// rather than an application that will not start.
	if root, err := git.DefaultRoot(); err == nil {
		core.gitops = gitops.NewService(core.clusters, core.argocd, git.NewCache(root))
	}

	// The cdk8s workspace is a cache for the same reasons the mirrors are: it
	// is an npm install, it rebuilds itself, and deleting it costs the time of
	// the next install. A machine that will not name a cache directory loses
	// resource authoring and keeps everything else.
	if root, err := os.UserCacheDir(); err == nil {
		core.authoring = authoring.NewService(core.clusters, core.argocd,
			filepath.Join(root, "biebie-kube", "authoring"))
	}

	if mcpDir, err := store.McpDataDir(); err == nil {
		if grantStore, err := grant.NewStore(mcpDir); err == nil {
			remoteStore, err := remote.NewStore(mcpDir)
			if err != nil {
				remoteStore = nil
			}
			core.mcp = mcp.NewService(core.clusters, clusters, core.resources, core.incident, core.certhealth, core.argocd, core.gitops, grantStore, remoteStore)
			core.mcp.SetBuildMetadata(mcp.BuildMetadata{Version: appVersion, Revision: buildRevision, Modified: buildModified})
			core.mcp.SetRemoteHTTP(st.Read().McpRemote)
			if grantStore.InstanceOwned() {
				if srv, err := bridge.NewServer(core.mcp); err == nil {
					core.mcpBridge = srv
				}
			}
		}
	}

	return core, nil
}

// Start brings up the parts that need a running application.
//
// Biebie Kube listens so Tobiro can report a profile coming up, and so
// a second launch can hand over its deep link instead of opening a duplicate
// window. Failing to bind is not fatal — the application simply loses those
// two conveniences.
func (c *Core) Start(onLink func(string)) {
	server, err := access.NewServer(access.ServerOptions{
		OnSessionChanged: c.onAccessSessionChanged,
		OnOpenLink:       onLink,
		OnError:          func(error) {},
	})
	if err == nil {
		if err := server.Start(); err == nil {
			c.server = server
		}
	}

	// A first run with no kubeconfig imported would show an empty window with
	// no obvious next step, so the conventional location is indexed silently.
	if len(c.store.Read().Kubeconfigs) == 0 {
		_, _ = c.configs.ImportDefault()
	}

	// Contexts become clusters before the window opens, so the first screen
	// already lists what the engineer can reach. This runs on every launch
	// rather than only the first, because a context added with kubectl since
	// last time is exactly the case worth catching — and it only ever considers
	// a context once, so nothing deleted comes back.
	c.imports.Sync()

	if c.mcpBridge != nil {
		_ = c.mcpBridge.Start()
	}
	if c.mcp != nil {
		c.mcp.SetEnabled(c.store.Read().McpEnabled)
		c.mcp.SetRemoteHTTP(c.store.Read().McpRemote)
		if c.store.Read().McpRemote.HttpEnabled {
			_ = c.mcp.StartRemoteHTTP()
		}
	}
}

// Stop releases every session before the process exits, so no port forward or
// exec stream is left holding a socket.
func (c *Core) Stop() {
	if c.mcp != nil {
		c.mcp.ShutdownGrants()
	}
	if c.mcpBridge != nil {
		_ = c.mcpBridge.Close()
	}
	if c.ai != nil {
		c.ai.CloseAll()
	}
	c.forwards.StopAll()
	c.terminals.CloseAll()
	c.logs.StopAll()
	c.clusters.CloseAll()
	if c.server != nil {
		_ = c.server.Close()
	}
}

// onAccessSessionChanged reacts to Tobiro reporting a profile moved.
//
// This is what completes the second scenario: a cluster left waiting for a
// customer network retries by itself when that network comes up, with no
// restart of either application.
func (c *Core) onAccessSessionChanged(event bctx.AccessSessionChanged) {
	c.access.Forget(event.ProfileID)
	emit(EventAccessChanged, event)

	c.reconcileAccessProfile(context.Background(), event.ProfileID)

	switch event.State {
	case bctx.AccessConnected:
		c.retryAccessOnce(context.Background(), event.ProfileID)
	case bctx.AccessDisconnected, bctx.AccessFailed:
		c.handleAccessDown(event.ProfileID)
	}
}

// emitter adapts the application to the event interface the internal services
// depend on, so none of them import Wails.
type emitter struct{}

func (emitter) Emit(event string, data any) { emit(event, data) }

// emit publishes an event to the frontend.
//
// The application is fetched rather than captured because services are
// constructed before application.New runs, and a nil application before then
// is an ordinary state: an event emitted during construction has no window to
// reach yet.
func emit(event string, data any) {
	app := application.Get()
	if app == nil {
		return
	}
	app.Event.Emit(event, data)
}

// describe strips internal detail from an error before it crosses to the UI.
func describe(err error) error {
	if err == nil {
		return nil
	}
	if home, homeErr := os.UserHomeDir(); homeErr == nil && home != "" {
		if trimmed := strings.ReplaceAll(err.Error(), home, "~"); trimmed != err.Error() {
			return fmt.Errorf("%s", trimmed)
		}
	}
	return err
}
