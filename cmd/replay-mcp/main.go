// Command replay-mcp is an MCP server for finding, staging and recording
// Rocket League replay moments.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ShakedShitrit/replay-mcp/internal/bridge"
	"github.com/ShakedShitrit/replay-mcp/internal/config"
	"github.com/ShakedShitrit/replay-mcp/internal/obs"
	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
	"github.com/ShakedShitrit/replay-mcp/internal/tools"
)

var version = "0.1.0-dev"

func main() {
	cfgPath := flag.String("config", config.DefaultPath(), "path to config.json")
	flag.Parse()
	// stdout carries the MCP protocol; logs go to stderr.
	log.SetOutput(os.Stderr)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	deps := &tools.Deps{
		Config: cfg,
		Loader: replayfile.NewLoader(cfg.CacheDir, cfg.DemosDir),
		Bridge: bridge.New(cfg.Bridge.Pipe, bridge.DialPipe),
		OBS:    obs.New(cfg.OBS),
	}
	defer deps.OBS.Close()
	defer deps.Bridge.Close()

	server := mcp.NewServer(&mcp.Implementation{Name: "replay-mcp", Version: version}, &mcp.ServerOptions{
		Instructions: "Rocket League replay control. Offline tools (replay_list, replay_index, moment_resolve by goal, replay_find_moments) " +
			"read .replay files. Live tools drive Rocket League through the ReplayBridge BakkesMod plugin; check bridge_status first. " +
			"Clock values are the in-game clock: \"2:13\" remaining, \"+0:45\" in overtime; a replay must be scanned (replay_scan) before resolving by clock. " +
			"Player \"me\" means whoever recorded the replay.",
	})
	tools.RegisterOffline(server, deps)
	tools.RegisterLive(server, deps)
	tools.RegisterLook(server, deps)
	tools.RegisterCapture(server, deps)
	tools.RegisterShots(server, deps)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Fatalf("server: %v", err)
	}
}
