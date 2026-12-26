package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os/exec"
	"strings"

	"github.com/cockroachdb/errors"
)

// kubectl reads the cluster with the kubectl of the PATH and its current context.
type kubectl struct {
	namespace string
}

func (k kubectl) secret(name string) (map[string]string, error) {
	out, found, err := k.get("secret", name)
	if err != nil || !found {
		return nil, err
	}
	var s struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(out, &s); err != nil {
		return nil, errors.WithStack(err)
	}
	values := make(map[string]string, len(s.Data))
	for key, b64 := range s.Data {
		v, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, errors.Wrapf(err, "Secret %s, key %s", name, key)
		}
		values[key] = string(v)
	}
	return values, nil
}

func (k kubectl) hasClaim(name string) (bool, error) {
	_, found, err := k.get("pvc", name)
	return found, err
}

// get returns an object as JSON, and whether it exists.
func (k kubectl) get(kind, name string) ([]byte, bool, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("kubectl", "get", kind, name, "-n", k.namespace, "-o", "json")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "NotFound") {
			return nil, false, nil
		}
		return nil, false, errors.Newf("kubectl get %s %s: %s", kind, name, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), true, nil
}
