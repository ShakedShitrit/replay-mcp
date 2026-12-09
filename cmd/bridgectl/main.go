// Command bridgectl talks to the ReplayBridge plugin directly, for testing:
//
//	bridgectl bridge.ping
//	bridgectl replay.seek '{"time": 42}'
//	bridgectl events
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/ShakedShitrit/replay-mcp/internal/bridge"
	"github.com/ShakedShitrit/replay-mcp/internal/config"
)

func main() {
	cfgPath := flag.String("config", config.DefaultPath(), "path to config.json")
	timeout := flag.Duration("timeout", 2*time.Minute, "call timeout")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: bridgectl [flags] <method> [params-json] | events")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() < 1 {
		flag.Usage()
		os.Exit(2)
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fail(err)
	}
	c := bridge.New(cfg.Bridge.Pipe, bridge.DialPipe)
	defer c.Close()

	if flag.Arg(0) == "events" {
		// Any call connects; ping, then stream notifications until interrupted.
		if err := c.Call(context.Background(), "bridge.ping", nil, nil); err != nil {
			fail(err)
		}
		for ev := range c.Events() {
			fmt.Printf("%s %s\n", ev.Event, ev.Data)
		}
		return
	}

	var params any
	if flag.NArg() > 1 {
		if err := json.Unmarshal([]byte(flag.Arg(1)), &params); err != nil {
			fail(fmt.Errorf("params must be JSON: %w", err))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	var out json.RawMessage
	if err := c.Call(ctx, flag.Arg(0), params, &out); err != nil {
		fail(err)
	}
	var pretty any
	_ = json.Unmarshal(out, &pretty)
	data, _ := json.MarshalIndent(pretty, "", "  ")
	fmt.Println(string(data))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
