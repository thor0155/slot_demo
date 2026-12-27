package main

import (
	"bytes"
	"io"
	"os"

	"github.com/cockroachdb/errors"
	"go.yaml.in/yaml/v3"
)

// secret is an ExternalSecret: the Secret it makes and where each of its
// keys comes from.
type secret struct {
	name string
	keys []key
}

// key is a key of a Secret and the Infisical secret that holds its value.
type key struct {
	key, remote string
}

type externalSecret struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Target struct {
			Name string `yaml:"name"`
		} `yaml:"target"`
		Data []struct {
			SecretKey string `yaml:"secretKey"`
			RemoteRef struct {
				Key string `yaml:"key"`
			} `yaml:"remoteRef"`
		} `yaml:"data"`
	} `yaml:"spec"`
}

// readManifest reads the ExternalSecrets of a multi-document YAML file.
func readManifest(path string) ([]secret, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return parseManifest(raw)
}

func parseManifest(raw []byte) ([]secret, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var secrets []secret
	remotes := map[string]string{}
	for {
		var doc externalSecret
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if doc.Kind != "ExternalSecret" {
			continue
		}
		name := doc.Spec.Target.Name
		if name == "" {
			name = doc.Metadata.Name
		}
		s := secret{name: name}
		for _, d := range doc.Spec.Data {
			if d.SecretKey == "" || d.RemoteRef.Key == "" {
				return nil, errors.Newf("%s: a data entry without secretKey or remoteRef.key", name)
			}
			// one Infisical secret, one Secret key: a renewal must not change
			// another Secret's value behind its back
			if other, ok := remotes[d.RemoteRef.Key]; ok {
				return nil, errors.Newf("%s and %s both read %s", other, name, d.RemoteRef.Key)
			}
			remotes[d.RemoteRef.Key] = name
			s.keys = append(s.keys, key{key: d.SecretKey, remote: d.RemoteRef.Key})
		}
		secrets = append(secrets, s)
	}
	if len(secrets) == 0 {
		return nil, errors.New("no ExternalSecret in the manifest")
	}
	return secrets, nil
}
