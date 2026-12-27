package main

import (
	"context"
	"os"

	"github.com/cockroachdb/errors"
	infisical "github.com/infisical/go-sdk"
)

// infisicalStore is the project's environment in Infisical, at its root path.
type infisicalStore struct {
	client      infisical.InfisicalClientInterface
	projectID   string
	environment string
}

// connect signs in with the machine identity of .env.
func connect(ctx context.Context) (*infisicalStore, error) {
	env := map[string]string{}
	for _, name := range []string{
		"INFISICAL_API_URL", "INFISICAL_PROJECT_ID", "INFISICAL_ENVIRONMENT",
		"INFISICAL_ADMIN_CLIENT_ID", "INFISICAL_ADMIN_CLIENT_SECRET",
	} {
		env[name] = os.Getenv(name)
		if env[name] == "" {
			return nil, errors.Newf("%s is not set: put it in .env (see .env.example)", name)
		}
	}
	refresh := false
	client := infisical.NewInfisicalClient(ctx, infisical.Config{
		SiteUrl:          env["INFISICAL_API_URL"],
		SilentMode:       true,
		AutoTokenRefresh: &refresh,
	})
	if _, err := client.Auth().UniversalAuthLogin(env["INFISICAL_ADMIN_CLIENT_ID"], env["INFISICAL_ADMIN_CLIENT_SECRET"]); err != nil {
		return nil, errors.Wrap(err, "sign in to Infisical as INFISICAL_ADMIN_CLIENT_ID")
	}
	return &infisicalStore{client: client, projectID: env["INFISICAL_PROJECT_ID"], environment: env["INFISICAL_ENVIRONMENT"]}, nil
}

func (s *infisicalStore) existing() (map[string]string, error) {
	res, err := s.client.Secrets().ListSecrets(infisical.ListSecretsOptions{
		ProjectID:   s.projectID,
		Environment: s.environment,
		SecretPath:  "/",
	})
	if err != nil {
		return nil, errors.Wrap(err, "list Infisical's secrets")
	}
	out := make(map[string]string, len(res.Secrets))
	for _, sec := range res.Secrets {
		out[sec.SecretKey] = sec.SecretValue
	}
	return out, nil
}

func (s *infisicalStore) create(name, value string) error {
	_, err := s.client.Secrets().Create(infisical.CreateSecretOptions{
		SecretKey:   name,
		ProjectID:   s.projectID,
		Environment: s.environment,
		SecretPath:  "/",
		Type:        "shared",
		SecretValue: value,
	})
	if err != nil {
		return errors.Wrapf(err, "create %s in Infisical", name)
	}
	return nil
}

func (s *infisicalStore) update(name, value string) error {
	_, err := s.client.Secrets().Update(infisical.UpdateSecretOptions{
		SecretKey:      name,
		ProjectID:      s.projectID,
		Environment:    s.environment,
		SecretPath:     "/",
		Type:           "shared",
		NewSecretValue: value,
	})
	if err != nil {
		return errors.Wrapf(err, "update %s in Infisical", name)
	}
	return nil
}
