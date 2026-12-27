package main

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const realManifest = "../../../../../deploy/bootstrap/overlays/local/secrets/external-secrets.yaml"

type fakeStore struct {
	values  map[string]string
	created []string
	updated []string
}

func (f *fakeStore) existing() (map[string]string, error) {
	out := map[string]string{}
	for k, v := range f.values {
		out[k] = v
	}
	return out, nil
}

func (f *fakeStore) create(name, value string) error {
	f.values[name] = value
	f.created = append(f.created, name)
	return nil
}

func (f *fakeStore) update(name, value string) error {
	f.values[name] = value
	f.updated = append(f.updated, name)
	return nil
}

type fakeCluster struct {
	secrets map[string]map[string]string
	claims  map[string]bool
}

func (f fakeCluster) secret(name string) (map[string]string, error) { return f.secrets[name], nil }
func (f fakeCluster) hasClaim(name string) (bool, error)            { return f.claims[name], nil }

var small = []secret{
	{name: "mysql-secret", keys: []key{{"MYSQL_ROOT_PASSWORD", "MYSQL_ROOT_PASSWORD"}, {"AUTH_DB_PASSWORD", "AUTH_DB_PASSWORD"}}},
	{name: "app-secrets", keys: []key{{"internal.token", "INTERNAL_TOKEN"}}},
}

func clusterOf(values map[string]map[string]string) fakeCluster {
	return fakeCluster{secrets: values, claims: map[string]bool{}}
}

func TestRealManifestMatchesTheGenerator(t *testing.T) {
	secrets, err := readManifest(realManifest)
	require.NoError(t, err)
	names := map[string]bool{}
	for _, s := range secrets {
		names[s.name] = true
	}
	for _, n := range renewable {
		assert.True(t, names[n], "renewable %s has an ExternalSecret", n)
	}
	// every key gets a new value: a key the generator does not know would
	// make -fresh fail on a new cluster
	values, err := generate(secrets)
	require.NoError(t, err)
	for _, s := range secrets {
		for _, k := range s.keys {
			assert.NotEmpty(t, values[k.remote], "%s/%s", s.name, k.key)
		}
	}
	assert.Len(t, values, countKeys(secrets))
}

func TestParseManifestRefusesASharedRemote(t *testing.T) {
	_, err := parseManifest([]byte(`
kind: ExternalSecret
metadata: { name: a }
spec: { data: [ { secretKey: x, remoteRef: { key: SAME } } ] }
---
kind: ExternalSecret
metadata: { name: b }
spec: { target: { name: b }, data: [ { secretKey: y, remoteRef: { key: SAME } } ] }
`))
	require.ErrorContains(t, err, "both read SAME")
}

func TestPasswordsHaveLettersAndDigits(t *testing.T) {
	for range 200 {
		pw, err := password()
		require.NoError(t, err)
		assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{40}$`), pw)
		assert.Regexp(t, `[a-f]`, pw)
		assert.Regexp(t, `[0-9]`, pw)
	}
}

func TestUploadFromClusterCreatesWhatIsMissing(t *testing.T) {
	st := &fakeStore{values: map[string]string{"MYSQL_ROOT_PASSWORD": "root"}}
	cl := clusterOf(map[string]map[string]string{
		"mysql-secret": {"MYSQL_ROOT_PASSWORD": "root", "AUTH_DB_PASSWORD": "auth"},
		"app-secrets":  {"internal.token": "tok\n"},
	})
	require.NoError(t, uploadFromCluster(st, cl, small))
	assert.ElementsMatch(t, []string{"AUTH_DB_PASSWORD", "INTERNAL_TOKEN"}, st.created)
	assert.Equal(t, "tok\n", st.values["INTERNAL_TOKEN"], "values as they are")
}

func TestUploadFromClusterRefusesAnotherValue(t *testing.T) {
	st := &fakeStore{values: map[string]string{"INTERNAL_TOKEN": "other"}}
	cl := clusterOf(map[string]map[string]string{
		"mysql-secret": {"MYSQL_ROOT_PASSWORD": "root", "AUTH_DB_PASSWORD": "auth"},
		"app-secrets":  {"internal.token": "tok"},
	})
	require.ErrorContains(t, uploadFromCluster(st, cl, small), "another value")
	assert.Empty(t, st.created, "nothing uploaded")
}

func TestUploadFromClusterMakesANewAdminBootstrap(t *testing.T) {
	st := &fakeStore{values: map[string]string{}}
	secrets := append([]secret{{name: "admin-bootstrap", keys: []key{{"password", "ADMIN_BOOTSTRAP_PASSWORD"}}}}, small...)
	cl := clusterOf(map[string]map[string]string{
		"mysql-secret": {"MYSQL_ROOT_PASSWORD": "root", "AUTH_DB_PASSWORD": "auth"},
		"app-secrets":  {"internal.token": "tok"},
	})
	require.NoError(t, uploadFromCluster(st, cl, secrets))
	pw := st.values["ADMIN_BOOTSTRAP_PASSWORD"]
	assert.Regexp(t, `^[0-9a-f]{40}$`, pw)
	assert.Equal(t, "root", st.values["MYSQL_ROOT_PASSWORD"])

	// again: Infisical's stays
	st.created = nil
	require.NoError(t, uploadFromCluster(st, cl, secrets))
	assert.Empty(t, st.created)
	assert.Equal(t, pw, st.values["ADMIN_BOOTSTRAP_PASSWORD"])
}

func TestUploadFromClusterNeedsEverySecret(t *testing.T) {
	st := &fakeStore{values: map[string]string{}}
	cl := clusterOf(map[string]map[string]string{"mysql-secret": {"MYSQL_ROOT_PASSWORD": "root", "AUTH_DB_PASSWORD": "auth"}})
	require.ErrorContains(t, uploadFromCluster(st, cl, small), "no Secret app-secrets")
	assert.Empty(t, st.created)
}

func TestUploadFresh(t *testing.T) {
	st := &fakeStore{values: map[string]string{}}
	require.NoError(t, uploadFresh(st, clusterOf(nil), small))
	assert.Len(t, st.created, 3)
	assert.Regexp(t, `^[0-9a-f]{40}$`, st.values["MYSQL_ROOT_PASSWORD"])
	assert.NotEmpty(t, st.values["INTERNAL_TOKEN"])
}

func TestUploadFreshRefuses(t *testing.T) {
	t.Run("Infisical has values", func(t *testing.T) {
		st := &fakeStore{values: map[string]string{"AUTH_DB_PASSWORD": "x"}}
		require.ErrorContains(t, uploadFresh(st, clusterOf(nil), small), "has AUTH_DB_PASSWORD already")
		assert.Empty(t, st.created)
	})
	t.Run("the cluster has its Secrets", func(t *testing.T) {
		st := &fakeStore{values: map[string]string{}}
		cl := clusterOf(map[string]map[string]string{"app-secrets": {"internal.token": "tok"}})
		require.ErrorContains(t, uploadFresh(st, cl, small), "the cluster has its Secrets")
		assert.Empty(t, st.created)
	})
	t.Run("MySQL's data is there", func(t *testing.T) {
		st := &fakeStore{values: map[string]string{}}
		cl := fakeCluster{claims: map[string]bool{"data-mysql-0": true}}
		require.ErrorContains(t, uploadFresh(st, cl, small), "data-mysql-0")
		assert.Empty(t, st.created)
	})
}

func TestRenew(t *testing.T) {
	st := &fakeStore{values: map[string]string{"MYSQL_ROOT_PASSWORD": "root", "AUTH_DB_PASSWORD": "auth", "INTERNAL_TOKEN": "tok"}}
	require.NoError(t, renew(st, small, []string{"mysql-secret"}))
	assert.ElementsMatch(t, []string{"MYSQL_ROOT_PASSWORD", "AUTH_DB_PASSWORD"}, st.updated)
	assert.NotEqual(t, "root", st.values["MYSQL_ROOT_PASSWORD"])
	assert.Equal(t, "tok", st.values["INTERNAL_TOKEN"], "the others stay")
}

func TestRenewRefuses(t *testing.T) {
	t.Run("a Secret whose keys encrypt data", func(t *testing.T) {
		st := &fakeStore{values: map[string]string{"INTERNAL_TOKEN": "tok"}}
		require.ErrorContains(t, renew(st, small, []string{"app-secrets"}), "cannot change on a running cluster")
		assert.Empty(t, st.updated)
	})
	t.Run("not uploaded yet", func(t *testing.T) {
		st := &fakeStore{values: map[string]string{"MYSQL_ROOT_PASSWORD": "root"}}
		require.ErrorContains(t, renew(st, small, []string{"mysql-secret"}), "has no AUTH_DB_PASSWORD")
		assert.Empty(t, st.updated)
	})
}
