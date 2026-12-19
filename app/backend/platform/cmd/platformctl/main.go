// Command platformctl manages game providers and the catalog through
// platform's internal gRPC API (docs/13-provider-integration.md): onboarding
// from a file (apply), and one change at a time. It is the platform side of
// onboarding; the provider checks its side with providercheck.
//
//	platformctl apply -f slotdemo.yaml          # providers, games and test players, as the file says
//	platformctl provider list
//	platformctl provider put acme --name "Acme Games" --callback-url https://acme.example/callbacks
//	platformctl provider secret acme            # a new secret, shown once
//	platformctl test-player add 42 --operator ops-amy --note "acme sandbox"
//	platformctl game test-launch acme-slots --user 42 --operator ops-amy
//	platformctl game put acme-slots --provider acme --name "Acme Slots" --launch-url https://acme.example/play
//	platformctl game icon acme-slots acme-slots.png
//	platformctl provider callbacks acme --status failed
//	platformctl provider resend acme 17
//	platformctl provider delete acme            # once its games are gone
//
// It reaches platform at --addr (PLATFORM_GRPC_ADDR) with the internal token
// in --token-file (INTERNAL_TOKEN_FILE). The defaults suit `task
// provider:ctl`, run from app/backend/platform against the local stack.
package main

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/cockroachdb/errors"
	"github.com/spf13/cobra"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/security"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func main() {
	if err := newRoot().Execute(); err != nil {
		os.Exit(1)
	}
}

// clients are platform's services the commands call.
type clients struct {
	providers platformv1.ProviderServiceClient
	games     platformv1.GameServiceClient
}

// cli holds the global flags and, once connected, the clients.
type cli struct {
	addr, tokenFile string
	timeout         time.Duration
	// dial connects; tests replace it.
	dial func(addr, token string, timeout time.Duration) (*clients, func(), error)
	c    *clients
	done func()
}

func dialPlatform(addr, token string, timeout time.Duration) (*clients, func(), error) {
	cc, err := grpcx.Dial("platform", addr, timeout, grpcx.WithInternalToken(token))
	if err != nil {
		return nil, nil, err
	}
	return &clients{providers: platformv1.NewProviderServiceClient(cc), games: platformv1.NewGameServiceClient(cc)},
		func() { _ = cc.Close(context.Background()) }, nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func newRoot() *cobra.Command {
	return newRootWith(&cli{dial: dialPlatform})
}

func newRootWith(x *cli) *cobra.Command {
	root := &cobra.Command{
		Use:           "platformctl",
		Short:         "Manage game providers and the catalog through platform's internal gRPC API",
		SilenceUsage:  true,
		SilenceErrors: false,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			token, err := security.ReadSecretFile(x.tokenFile)
			if err != nil {
				return errors.Wrap(err, "the internal token (--token-file)")
			}
			x.c, x.done, err = x.dial(x.addr, token, x.timeout)
			return err
		},
		PersistentPostRun: func(*cobra.Command, []string) {
			if x.done != nil {
				x.done()
			}
		},
	}
	f := root.PersistentFlags()
	f.StringVar(&x.addr, "addr", envOr("PLATFORM_GRPC_ADDR", "127.0.0.1:9087"), "platform's gRPC server (PLATFORM_GRPC_ADDR)")
	f.StringVar(&x.tokenFile, "token-file", envOr("INTERNAL_TOKEN_FILE", "../../../.secrets/internal.token"),
		"file holding the internal token (INTERNAL_TOKEN_FILE)")
	f.DurationVar(&x.timeout, "timeout", 10*time.Second, "how long one call may take")
	root.AddCommand(applyCmd(x), providerCmd(x), gameCmd(x), testPlayerCmd(x))
	// cmd.Println writes to stderr unless an output is set: answers go to
	// stdout, so they can be piped and captured.
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	return root
}

// show prints an answer as JSON.
func show(cmd *cobra.Command, m proto.Message) error {
	b, err := protojson.MarshalOptions{Multiline: true, Indent: "  ", UseProtoNames: true}.Marshal(m)
	if err != nil {
		return errors.WithStack(err)
	}
	cmd.Println(string(b))
	return nil
}

func uintArg(s, what string) (uint64, error) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 {
		return 0, errors.Newf("%s must be a positive number: %q", what, s)
	}
	return n, nil
}

// enum reads the name of an enum value: active for PROVIDER_STATUS_ACTIVE,
// say ("" for the zero value).
func enum[E ~int32](prefix string, values map[string]int32, name string) (E, error) {
	if name == "" {
		return 0, nil
	}
	v, ok := values[prefix+strings.ToUpper(name)]
	if !ok || v == 0 {
		return 0, errors.Newf("unknown value %q", name)
	}
	return E(v), nil
}

func providerStatus(name string) (platformv1.ProviderStatus, error) {
	return enum[platformv1.ProviderStatus]("PROVIDER_STATUS_", platformv1.ProviderStatus_value, name)
}

func gameStatus(name string) (platformv1.GameStatus, error) {
	return enum[platformv1.GameStatus]("GAME_STATUS_", platformv1.GameStatus_value, name)
}

func callbackStatus(name string) (platformv1.CallbackStatus, error) {
	return enum[platformv1.CallbackStatus]("CALLBACK_STATUS_", platformv1.CallbackStatus_value, name)
}

// findProvider is the provider with code, nil if there is none.
func findProvider(ctx context.Context, c *clients, code string) (*platformv1.Provider, error) {
	res, err := c.providers.ListProviders(ctx, &platformv1.ListProvidersRequest{})
	if err != nil {
		return nil, err
	}
	for _, p := range res.GetProviders() {
		if p.GetCode() == code {
			return p, nil
		}
	}
	return nil, nil
}

func providerCmd(x *cli) *cobra.Command {
	cmd := &cobra.Command{Use: "provider", Short: "Game providers"}

	list := &cobra.Command{Use: "list", Short: "List providers", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := x.c.providers.ListProviders(cmd.Context(), &platformv1.ListProvidersRequest{})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}

	var name, status, callbackURL string
	put := &cobra.Command{Use: "put CODE", Short: "Add a provider, or replace its name, status and callback URL",
		Long: "Add a provider, or replace its name, status and callback URL. Flags left out keep the provider's " +
			"current values; a new provider is active unless --status says otherwise.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := &platformv1.PutProviderRequest{Code: args[0], Status: platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE}
			// Any failure to look the provider up stops here: put with the
			// defaults would reactivate a suspended provider.
			cur, err := findProvider(cmd.Context(), x.c, args[0])
			if err != nil {
				return err
			}
			if cur != nil {
				req.Name, req.Status, req.CallbackUrl = cur.GetName(), cur.GetStatus(), cur.GetCallbackUrl()
			}
			f := cmd.Flags()
			if f.Changed("name") {
				req.Name = name
			}
			if f.Changed("status") {
				s, err := providerStatus(status)
				if err != nil {
					return errors.Wrap(err, "--status: active or suspended")
				}
				req.Status = s
			}
			if f.Changed("callback-url") {
				req.CallbackUrl = callbackURL
			}
			res, err := x.c.providers.PutProvider(cmd.Context(), req)
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}
	put.Flags().StringVar(&name, "name", "", "the provider's name (required for a new one)")
	put.Flags().StringVar(&status, "status", "", "active or suspended")
	put.Flags().StringVar(&callbackURL, "callback-url", "", "where its balance callbacks go (empty: none)")

	var secretFile string
	secret := &cobra.Command{Use: "secret CODE", Short: "Replace the provider's secret: a new one, shown once, or --secret-file's",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := &platformv1.SetProviderSecretRequest{Code: args[0]}
			if secretFile != "" {
				s, err := security.ReadSecretFile(secretFile)
				if err != nil {
					return err
				}
				req.Secret = s
			}
			res, err := x.c.providers.SetProviderSecret(cmd.Context(), req)
			if err != nil {
				return err
			}
			if secretFile != "" {
				cmd.Println("imported the secret; the old one stops working")
				return nil
			}
			cmd.Println("secret (shown once; the old one stops working):", res.GetSecret())
			return nil
		}}
	secret.Flags().StringVar(&secretFile, "secret-file", "", "import the secret in this file instead of making one")

	del := &cobra.Command{Use: "delete CODE", Short: "Remove a provider whose games are all gone", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := x.c.providers.DeleteProvider(cmd.Context(), &platformv1.DeleteProviderRequest{Code: args[0]}); err != nil {
				return err
			}
			cmd.Println("deleted provider", args[0])
			return nil
		}}

	unlink := &cobra.Command{Use: "unlink CODE USER_ID", Short: "Take a player away from a provider", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := uintArg(args[1], "USER_ID")
			if err != nil {
				return err
			}
			if _, err := x.c.providers.UnlinkPlayer(cmd.Context(), &platformv1.UnlinkPlayerRequest{Code: args[0], UserId: uid}); err != nil {
				return err
			}
			cmd.Println("unlinked player", uid, "from", args[0])
			return nil
		}}

	var cbStatus string
	var cbLimit int32
	callbacks := &cobra.Command{Use: "callbacks CODE", Short: "The provider's latest balance callbacks", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := callbackStatus(cbStatus)
			if err != nil {
				return errors.Wrap(err, "--status: pending, delivered or failed")
			}
			res, err := x.c.providers.ListCallbacks(cmd.Context(), &platformv1.ListCallbacksRequest{Code: args[0], Status: s, Limit: cbLimit})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}
	callbacks.Flags().StringVar(&cbStatus, "status", "", "pending, delivered or failed (default: any)")
	callbacks.Flags().Int32Var(&cbLimit, "limit", 0, "at most this many, up to 200 (default 50)")

	resend := &cobra.Command{Use: "resend CODE ID", Short: "Send a failed callback again", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uintArg(args[1], "ID")
			if err != nil {
				return err
			}
			res, err := x.c.providers.ResendCallback(cmd.Context(), &platformv1.ResendCallbackRequest{Code: args[0], Id: id})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}

	cmd.AddCommand(list, put, secret, del, unlink, callbacks, resend)
	return cmd
}

func gameCmd(x *cli) *cobra.Command {
	cmd := &cobra.Command{Use: "game", Short: "The game catalog"}

	list := &cobra.Command{Use: "list", Short: "List every game, listed or not", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := x.c.games.ListGames(cmd.Context(), &platformv1.ListGamesRequest{})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}

	var provider, name, status, launchURL string
	var sort int32
	put := &cobra.Command{Use: "put CODE", Short: "Add a game, or replace its fields", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := gameStatus(status)
			if err != nil {
				return errors.Wrap(err, "--status: active, maintenance or hidden")
			}
			res, err := x.c.games.PutGame(cmd.Context(), &platformv1.PutGameRequest{Code: args[0], Provider: provider,
				Name: name, Status: s, Sort: sort, LaunchUrl: launchURL})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}
	put.Flags().StringVar(&provider, "provider", "", "the game's provider (required)")
	put.Flags().StringVar(&name, "name", "", "the game's name (required)")
	put.Flags().StringVar(&status, "status", "active", "active, maintenance or hidden")
	put.Flags().StringVar(&launchURL, "launch-url", "", "where the game is opened (an http(s) URL)")
	put.Flags().Int32Var(&sort, "sort", 0, "the lobby's order, lowest first")

	icon := &cobra.Command{Use: "icon CODE FILE", Short: "Set the game's icon: a square PNG, JPEG or WebP, 256 to 1024 pixels a side, at most 256 KB",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := setIcon(cmd.Context(), x.c, args[0], args[1])
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}

	del := &cobra.Command{Use: "delete CODE", Short: "Remove a game and its icon from the catalog", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := x.c.games.DeleteGame(cmd.Context(), &platformv1.DeleteGameRequest{Code: args[0]}); err != nil {
				return err
			}
			cmd.Println("deleted game", args[0])
			return nil
		}}

	var user uint64
	var operator, lang string
	launch := &cobra.Command{Use: "test-launch CODE", Short: "A launch URL for a test player, also of a game not listed; it works once, within an hour",
		Long: "A launch URL for a test player, also of a game not listed; it works once, within an hour. " +
			"Redeeming it links the player to the game's provider for good.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := x.c.games.TestLaunch(cmd.Context(), &platformv1.TestLaunchRequest{Code: args[0], UserId: user,
				Lang: lang, Operator: operator})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}
	launch.Flags().Uint64Var(&user, "user", 0, "the test player's ID (required)")
	launch.Flags().StringVar(&operator, "operator", "", "who asks, logged (required)")
	launch.Flags().StringVar(&lang, "lang", "", "en or zh-TW (default: the first the platform supports)")

	cmd.AddCommand(list, put, icon, del, launch)
	return cmd
}

func setIcon(ctx context.Context, c *clients, code, file string) (*platformv1.SetGameIconResponse, error) {
	image, err := os.ReadFile(file) //nolint:gosec // the operator's own file
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return c.games.SetGameIcon(ctx, &platformv1.SetGameIconRequest{Code: code, Image: image})
}

func testPlayerCmd(x *cli) *cobra.Command {
	cmd := &cobra.Command{Use: "test-player", Short: "The player accounts kept for testing providers' games"}

	list := &cobra.Command{Use: "list", Short: "List the test players", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := x.c.providers.ListTestPlayers(cmd.Context(), &platformv1.ListTestPlayersRequest{})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}

	var operator, note string
	add := &cobra.Command{Use: "add USER_ID", Short: "Keep a player account for testing", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := uintArg(args[0], "USER_ID")
			if err != nil {
				return err
			}
			res, err := x.c.providers.PutTestPlayer(cmd.Context(), &platformv1.PutTestPlayerRequest{UserId: uid, Operator: operator, Note: note})
			if err != nil {
				return err
			}
			return show(cmd, res)
		}}
	add.Flags().StringVar(&operator, "operator", "", "who adds it (required)")
	add.Flags().StringVar(&note, "note", "", "what it is for")

	remove := &cobra.Command{Use: "remove USER_ID", Short: "Stop keeping a player account for testing", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := uintArg(args[0], "USER_ID")
			if err != nil {
				return err
			}
			if _, err := x.c.providers.DeleteTestPlayer(cmd.Context(), &platformv1.DeleteTestPlayerRequest{UserId: uid}); err != nil {
				return err
			}
			cmd.Println("removed test player", uid)
			return nil
		}}

	cmd.AddCommand(list, add, remove)
	return cmd
}

// waitReady makes the first call wait until platform answers (it may still
// be starting, as in docker compose), for up to wait.
func waitReady(ctx context.Context, c *clients, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	_, err := c.providers.ListProviders(ctx, &platformv1.ListProvidersRequest{}, grpc.WaitForReady(true))
	if err != nil {
		return errors.Wrapf(err, "platform not ready within %s", wait)
	}
	return nil
}
