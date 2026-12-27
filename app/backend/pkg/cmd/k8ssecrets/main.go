// Command k8ssecrets puts the Kubernetes cluster's secrets in Infisical, from
// which External Secrets Operator makes the Secrets of the slot-demo
// namespace (docs/08-infrastructure.md#secrets). What it puts there comes
// from the ExternalSecrets (-manifest): each names a Secret's key and the
// Infisical secret it holds.
//
//	k8ssecrets upload         the cluster's current Secrets, those of a release
//	                          before Infisical (task k8s:secrets:upload)
//	k8ssecrets upload -fresh  new values for all of them, for a new cluster
//	k8ssecrets renew NAME...  new passwords for mysql-secret, redis-secret or
//	                          admin-bootstrap (task k8s:secrets:renew)
//
// It signs in to Infisical as a machine identity that may write the project's
// secrets: INFISICAL_ADMIN_CLIENT_ID and INFISICAL_ADMIN_CLIENT_SECRET, with
// INFISICAL_API_URL, INFISICAL_PROJECT_ID and INFISICAL_ENVIRONMENT (.env).
// It prints the secrets' names, never their values.
package main

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "k8ssecrets:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: k8ssecrets upload [-fresh] | renew NAME...")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	manifest := fs.String("manifest", "deploy/bootstrap/overlays/local/secrets/external-secrets.yaml", "the ExternalSecrets")
	namespace := fs.String("namespace", "slot-demo", "the cluster's namespace")
	fresh := fs.Bool("fresh", false, "upload: new values for every secret, for a new cluster")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	secrets, err := readManifest(*manifest)
	if err != nil {
		return err
	}
	cluster := kubectl{namespace: *namespace}
	ctx := context.Background()
	switch args[0] {
	case "upload":
		store, err := connect(ctx)
		if err != nil {
			return err
		}
		if *fresh {
			return uploadFresh(store, cluster, secrets)
		}
		return uploadFromCluster(store, cluster, secrets)
	case "renew":
		if fs.NArg() == 0 {
			return errors.Newf("renew which? %s", strings.Join(renewable, ", "))
		}
		store, err := connect(ctx)
		if err != nil {
			return err
		}
		return renew(store, secrets, fs.Args())
	default:
		return errors.Newf("unknown command %q: upload or renew", args[0])
	}
}

// renewable are the Secrets whose values may change on a running cluster:
// the others hold the keys its data is encrypted with (TOTP secrets,
// provider secrets) or NATS's users, which NATS reads only when installed.
var renewable = []string{"mysql-secret", "redis-secret", "admin-bootstrap"}

// newIfMissing are the Secrets upload makes new values for when the cluster
// has none: nothing depends on them yet. admin-bootstrap counts only while
// there is no admin, and releases before 12.6 had none (a literal password).
var newIfMissing = []string{"admin-bootstrap"}

// store is what the commands need of Infisical.
type store interface {
	// existing returns the secrets of the environment, name to value.
	existing() (map[string]string, error)
	create(name, value string) error
	update(name, value string) error
}

// cluster is what the commands need of the Kubernetes cluster.
type cluster interface {
	// secret returns a Secret's values, key to value; nil when it does not exist.
	secret(name string) (map[string]string, error)
	hasClaim(name string) (bool, error)
}

func uploadFromCluster(st store, cl cluster, secrets []secret) error {
	have, err := st.existing()
	if err != nil {
		return err
	}
	type item struct{ remote, value string }
	var todo []item
	for _, s := range secrets {
		values, err := cl.secret(s.name)
		if err != nil {
			return err
		}
		if values == nil && slices.Contains(newIfMissing, s.name) {
			// Infisical's, from an upload before; new ones otherwise
			if values = fromStore(s, have); values == nil {
				if values, err = generateFor(s); err != nil {
					return err
				}
			}
		}
		if values == nil {
			return errors.Newf("the cluster has no Secret %s: upload -fresh is for a new cluster", s.name)
		}
		for _, k := range s.keys {
			v, ok := values[k.key]
			if !ok {
				return errors.Newf("the cluster's Secret %s has no key %s", s.name, k.key)
			}
			if old, ok := have[k.remote]; ok {
				if old != v {
					return errors.Newf("Infisical has %s with another value than the cluster's %s/%s: nothing uploaded", k.remote, s.name, k.key)
				}
				continue
			}
			todo = append(todo, item{k.remote, v})
		}
	}
	for _, it := range todo {
		if err := st.create(it.remote, it.value); err != nil {
			return err
		}
		fmt.Println("uploaded", it.remote)
	}
	fmt.Printf("Infisical has the cluster's %d secrets (%d new)\n", countKeys(secrets), len(todo))
	return nil
}

func uploadFresh(st store, cl cluster, secrets []secret) error {
	have, err := st.existing()
	if err != nil {
		return err
	}
	for _, s := range secrets {
		for _, k := range s.keys {
			if _, ok := have[k.remote]; ok {
				return errors.Newf("Infisical has %s already: -fresh is for a new cluster and an empty environment (renew changes passwords)", k.remote)
			}
		}
	}
	if values, err := cl.secret("app-secrets"); err != nil {
		return err
	} else if values != nil {
		return errors.New("the cluster has its Secrets: new values would replace the keys its data is encrypted with. upload without -fresh puts the current ones in Infisical")
	}
	if ok, err := cl.hasClaim("data-mysql-0"); err != nil {
		return err
	} else if ok {
		return errors.New("MySQL's data is still there (the claim data-mysql-0, kept by k8s:delete), with its users' passwords and data encrypted with the old keys: -fresh is for a new cluster (task k8s:delete:all removes the data)")
	}
	values, err := generate(secrets)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if err := st.create(name, values[name]); err != nil {
			return err
		}
		fmt.Println("uploaded", name)
	}
	fmt.Printf("Infisical has %d new secrets\n", len(values))
	return nil
}

func renew(st store, secrets []secret, names []string) error {
	var chosen []secret
	for _, n := range names {
		if !slices.Contains(renewable, n) {
			return errors.Newf("%s cannot change on a running cluster (only %s can): its keys encrypt the data, or NATS reads it only when installed", n, strings.Join(renewable, ", "))
		}
		s, ok := find(secrets, n)
		if !ok {
			return errors.Newf("no ExternalSecret %s", n)
		}
		chosen = append(chosen, s)
	}
	have, err := st.existing()
	if err != nil {
		return err
	}
	values, err := generate(chosen)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if _, ok := have[name]; !ok {
			return errors.Newf("Infisical has no %s: upload first", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if err := st.update(name, values[name]); err != nil {
			return err
		}
		fmt.Println("renewed", name)
	}
	for _, s := range chosen {
		if s.name == "admin-bootstrap" {
			fmt.Println("admin-bootstrap counts only while there is no admin: an admin made already keeps its password (k8s:admin prints the new one)")
		}
	}
	return nil
}

// fromStore returns a Secret's values as Infisical has them, by its keys;
// nil unless it has all of them.
func fromStore(s secret, have map[string]string) map[string]string {
	values := make(map[string]string, len(s.keys))
	for _, k := range s.keys {
		v, ok := have[k.remote]
		if !ok {
			return nil
		}
		values[k.key] = v
	}
	return values
}

func countKeys(secrets []secret) int {
	n := 0
	for _, s := range secrets {
		n += len(s.keys)
	}
	return n
}

func find(secrets []secret, name string) (secret, bool) {
	for _, s := range secrets {
		if s.name == name {
			return s, true
		}
	}
	return secret{}, false
}
