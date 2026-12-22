// Command vw is the VaultWatch command-line client.
//
// Phase 0 supports only `version` and `status`. The full CLI arrives in
// P1.15 (minimal) and P2.7 (cobra-based, full).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/TuetrungNguyen/vaultwatch/internal/server"
	"github.com/TuetrungNguyen/vaultwatch/internal/version"
)

const usage = `usage: vw <command>

commands:
  version   print the CLI version
  status    query the server health endpoint ($VW_ADDR, default http://127.0.0.1:8200)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println(version.String())
	case "status":
		os.Exit(status())
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func status() int {
	addr := os.Getenv("VW_ADDR")
	if addr == "" {
		addr = "http://127.0.0.1:8200"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	u, err := url.Parse(addr)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fmt.Fprintf(os.Stderr, "error: VW_ADDR must be an http(s) URL, got %q\n", addr)
		return 1
	}
	// #nosec G704 -- operator-configured server address, validated above.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.JoinPath("/v1/sys/health").String(), nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	// #nosec G704 -- the CLI's job is to call the server address the operator configured (validated above).
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	defer resp.Body.Close()

	var h server.HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		fmt.Fprintln(os.Stderr, "error: bad response:", err)
		return 1
	}
	fmt.Printf("server:  %s\nstatus:  %s\nversion: %s (%s)\n", addr, h.Status, h.Version, h.Commit)
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
