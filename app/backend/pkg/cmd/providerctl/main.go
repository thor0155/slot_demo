// Command providerctl onboards and manages game providers through the
// platform's internal API (docs/13-provider-integration.md). It is the
// platform side of onboarding; the provider checks its side with
// providercheck.
//
//	providerctl onboard acme -name "Acme Games" -callback-url https://acme.example/callbacks
//	providerctl list
//	providerctl status acme suspended
//	providerctl secret acme                     # a new secret, shown once
//	providerctl games
//	providerctl test-player add 42 -operator ops-amy -note "acme sandbox"
//	providerctl test-launch acme-slots -user 42 -operator ops-amy # a launch of a game not listed yet (once, within an hour)
//	providerctl list-game acme-slots -provider acme -name "Acme Slots" -launch-url https://acme.example/play
//	providerctl icon acme-slots acme-slots.png  # an icon the provider sent some other way
//	providerctl callbacks acme -status failed
//	providerctl resend acme 17
//	providerctl delete acme                     # once its games are gone
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	platform  = "http://localhost:8087"
	tokenFile = "../../../.secrets/internal.token"
)

func usage() {
	fmt.Fprintln(os.Stderr, `usage: providerctl [-platform URL] [-token-file FILE] COMMAND [ARGS]

commands:
  onboard CODE -name NAME [-callback-url URL] [-secret-file FILE]
                       add a new, active provider and set its secret: a new
                       one, shown once, or the one in FILE. An existing
                       provider is refused: change it with status or secret
  list                 list providers
  status CODE active|suspended
  secret CODE [-secret-file FILE]
                       replace the provider's secret; the old one stops working
  games                list every game, listed or not
  test-players         list the test players
  test-player add ID -operator NAME [-note TEXT]
  test-player remove ID
                       the player accounts kept for testing providers' games
  test-launch GAME -user ID -operator NAME [-lang en|zh-TW]
                       a launch URL for a test player, also for a game not
                       listed; it works once, within an hour. Redeeming it
                       links the player to the game's provider for good
  unlink CODE ID       take a player away from a provider
  list-game GAME -provider CODE -name NAME -launch-url URL [-sort N] [-status active|maintenance|hidden]
  icon GAME FILE       set the game's icon: a square PNG, JPEG or WebP, 256 to
                       1024 pixels a side, at most 256 KB. Providers upload
                       their own through the provider API
  callbacks CODE [-status pending|delivered|failed]
  resend CODE ID       send a failed callback again
  delete CODE          remove a provider whose games are all gone`)
	os.Exit(2)
}

func main() {
	global := flag.NewFlagSet("providerctl", flag.ExitOnError)
	global.StringVar(&platform, "platform", platform, "platform base URL")
	global.StringVar(&tokenFile, "token-file", tokenFile, "file holding the internal token")
	global.Usage = usage
	_ = global.Parse(os.Args[1:])
	args := global.Args()
	if len(args) == 0 {
		usage()
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "onboard":
		onboard(args)
	case "list":
		show(call("GET", "/providers", nil))
	case "status":
		need(args, 2)
		p := provider(args[0])
		p["status"] = args[1]
		show(call("PUT", "/providers/"+args[0], p))
	case "secret":
		fs := flag.NewFlagSet("secret", flag.ExitOnError)
		file := fs.String("secret-file", "", "import this secret instead of making one")
		code := first(args)
		_ = fs.Parse(args[1:])
		show(call("POST", "/providers/"+code+"/secret", secretBody(*file)))
	case "games":
		show(call("GET", "/games", nil))
	case "test-players":
		show(call("GET", "/test-players", nil))
	case "test-player":
		need(args, 2)
		switch args[0] {
		case "add":
			fs := flag.NewFlagSet("test-player add", flag.ExitOnError)
			operator := fs.String("operator", "", "who adds it (required)")
			note := fs.String("note", "", "what it is for")
			_ = fs.Parse(args[2:])
			if *operator == "" {
				usage()
			}
			show(call("PUT", "/test-players/"+args[1], map[string]any{"operator": *operator, "note": *note}))
		case "remove":
			show(call("DELETE", "/test-players/"+args[1], nil))
		default:
			usage()
		}
	case "test-launch":
		fs := flag.NewFlagSet("test-launch", flag.ExitOnError)
		user := fs.String("user", "", "test player ID (required)")
		operator := fs.String("operator", "", "who asks (required, logged)")
		lang := fs.String("lang", "", "en or zh-TW")
		game := first(args)
		_ = fs.Parse(args[1:])
		if *user == "" || *operator == "" {
			usage()
		}
		show(call("POST", "/games/"+game+"/test-launch", map[string]any{"user_id": *user, "operator": *operator, "lang": *lang}))
	case "unlink":
		need(args, 2)
		show(call("DELETE", "/providers/"+args[0]+"/players/"+args[1], nil))
	case "icon":
		need(args, 2)
		data, err := os.ReadFile(args[1])
		if err != nil {
			fail(err)
		}
		show(call("PUT", "/games/"+args[0]+"/icon", data))
	case "list-game":
		fs := flag.NewFlagSet("list-game", flag.ExitOnError)
		prov := fs.String("provider", "", "provider code (required)")
		name := fs.String("name", "", "game name (required)")
		launch := fs.String("launch-url", "", "launch URL (required)")
		sort := fs.Int("sort", 100, "lobby order")
		status := fs.String("status", "active", "active, maintenance or hidden")
		game := first(args)
		_ = fs.Parse(args[1:])
		if *prov == "" || *name == "" || *launch == "" {
			usage()
		}
		show(call("PUT", "/games/"+game, map[string]any{"provider": *prov, "name": *name, "status": *status,
			"sort": *sort, "launch_url": *launch}))
	case "callbacks":
		fs := flag.NewFlagSet("callbacks", flag.ExitOnError)
		status := fs.String("status", "", "pending, delivered or failed")
		code := first(args)
		_ = fs.Parse(args[1:])
		path := "/providers/" + code + "/callbacks"
		if *status != "" {
			path += "?status=" + *status
		}
		show(call("GET", path, nil))
	case "delete":
		need(args, 1)
		show(call("DELETE", "/providers/"+args[0], nil))
	case "resend":
		need(args, 2)
		show(call("POST", "/providers/"+args[0]+"/callbacks/"+args[1]+"/resend", nil))
	default:
		usage()
	}
}

func onboard(args []string) {
	fs := flag.NewFlagSet("onboard", flag.ExitOnError)
	name := fs.String("name", "", "provider name (required)")
	callback := fs.String("callback-url", "", "where the provider takes balance callbacks")
	file := fs.String("secret-file", "", "import this secret instead of making one")
	code := first(args)
	_ = fs.Parse(args[1:])
	if *name == "" {
		usage()
	}
	// a PUT replaces every field: on an existing provider it would drop
	// its callback URL, lift a suspension and replace its secret
	if exists(code) {
		fail(fmt.Errorf("provider %s exists: change it with status or secret", code))
	}
	body := map[string]any{"name": *name, "status": "active"}
	if *callback != "" {
		body["callback_url"] = *callback
	}
	show(call("PUT", "/providers/"+code, body))
	fmt.Println("secret (shown once, hand it over safely):")
	show(call("POST", "/providers/"+code+"/secret", secretBody(*file)))
	fmt.Printf("next: the provider registers its games (PUT %s/api/platform/v1/provider/games/:code)\n", platform)
	fmt.Println("      and runs providercheck with a test launch; then: providerctl list-game")
}

func exists(code string) bool {
	var list []map[string]any
	if err := json.Unmarshal(call("GET", "/providers", nil), &list); err != nil {
		fail(err)
	}
	for _, p := range list {
		if p["code"] == code {
			return true
		}
	}
	return false
}

// provider reads a provider's current fields, so a change keeps the rest.
func provider(code string) map[string]any {
	var list []map[string]any
	if err := json.Unmarshal(call("GET", "/providers", nil), &list); err != nil {
		fail(err)
	}
	for _, p := range list {
		if p["code"] == code {
			return map[string]any{"name": p["name"], "status": p["status"], "callback_url": p["callback_url"]}
		}
	}
	fail(fmt.Errorf("no provider %s", code))
	return nil
}

func secretBody(file string) any {
	if file == "" {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		fail(err)
	}
	return map[string]any{"secret": strings.TrimSpace(string(b))}
}

// call sends an internal API request and returns its data, or exits with
// the platform's error. A []byte body is sent as it is, anything else as
// JSON.
func call(method, path string, body any) json.RawMessage {
	token, err := os.ReadFile(tokenFile)
	if err != nil {
		fail(err)
	}
	var rd io.Reader
	ctype := "application/json"
	if raw, ok := body.([]byte); ok {
		rd, ctype = bytes.NewReader(raw), "application/octet-stream"
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, platform+"/internal/v1"+path, rd)
	if err != nil {
		fail(err)
	}
	req.Header.Set("X-Internal-Token", strings.TrimSpace(string(token)))
	if body != nil {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		fail(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || resp.StatusCode >= 300 {
		if env.Error != nil {
			fail(fmt.Errorf("%s %s: %d %s: %s", method, path, resp.StatusCode, env.Error.Code, env.Error.Message))
		}
		fail(fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, raw))
	}
	return env.Data
}

func show(data json.RawMessage) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		fmt.Println(string(data))
		return
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false) // launch URLs keep their &
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func first(args []string) string {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		usage()
	}
	return args[0]
}

func need(args []string, n int) {
	if len(args) < n {
		usage()
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "providerctl:", err)
	os.Exit(1)
}
