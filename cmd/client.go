package cmd

import (
	"fmt"

	"github.com/spf13/viper"

	"github.com/alexhokl/confluence-cli/swagger"
)

// siteURL overrides the URL of the Confluence site (the /wiki base) when it
// is not empty. Tests point it at a fake server; it is empty otherwise.
var siteURL string

// confluenceBaseURL returns the base URL of the Confluence site in the
// configured organization, e.g. https://my-org.atlassian.net/wiki. Every API
// call builds its URL from it.
func confluenceBaseURL() string {
	if siteURL != "" {
		return siteURL
	}
	return fmt.Sprintf("https://%s.atlassian.net/wiki", viper.GetString("organization"))
}

// newAPIClient returns a client of version 2 of the Confluence REST API of
// the configured site.
func newAPIClient() *swagger.APIClient {
	cfg := swagger.NewConfiguration()
	cfg.Servers = swagger.ServerConfigurations{
		swagger.ServerConfiguration{URL: confluenceBaseURL() + "/api/v2"},
	}
	return swagger.NewAPIClient(cfg)
}
