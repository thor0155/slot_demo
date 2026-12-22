package apierr

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// codes.json is what the clients' tests read: it must be the catalog.
func TestCodesFileIsCurrent(t *testing.T) {
	want, err := CodesJSON()
	require.NoError(t, err)
	got, err := os.ReadFile("codes.json")
	require.NoError(t, err)
	assert.Equal(t, string(want), strings.ReplaceAll(string(got), "\r\n", "\n"), "codes.json is stale: run go generate ./apierr")
}

// Every Code* constant is in the catalog, so no client misses a new one.
func TestCatalogHasEveryCode(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "apierr.go", nil, 0)
	require.NoError(t, err)
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			if !strings.HasPrefix(name.Name, "Code") || i >= len(spec.Values) {
				continue
			}
			lit, ok := spec.Values[i].(*ast.BasicLit)
			if !ok {
				continue
			}
			n++
			assert.Contains(t, Catalog, strings.Trim(lit.Value, `"`), name.Name)
		}
		return true
	})
	assert.Positive(t, n)
}
