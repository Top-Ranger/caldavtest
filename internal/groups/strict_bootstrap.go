package groups

import (
	"context"
	"fmt"
	"net/http"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictBootstrapOptions struct {
	Transport *http.Transport
}

func strictBootstrapDeployedRun(ctx context.Context, t *harness.T, opts strictBootstrapOptions) error {
	endpoints := strictDeployedEndpoints(t.Feats, true)
	if len(endpoints) == 0 {
		return fmt.Errorf("19f.17 no real DNS TLS endpoints")
	}
	for _, item := range endpoints {
		result, err := strictRunDeployedBootstrap(ctx, t, item.kind, item.endpoint, opts.Transport, true, false)
		if err != nil {
			return fmt.Errorf("19f.17 %s deployed TLS bootstrap: %w", item.kind, err)
		}
		if result.Domain != t.Feats.ServiceDomain || result.Endpoint != item.endpoint || result.Endpoint.Scheme != "https" || result.Principal == "" || result.Attempts < 1 {
			t.Errorf("19f.17 %s returned an inconsistent deployed TLS bootstrap result", item.kind)
			continue
		}
		t.Notef("19f.17 deployed %s tls=verified attempts=%d identifier-fallback=%t principal=true", item.kind, result.Attempts, result.Attempts > 1)
	}
	return nil
}

func strictBootstrapCase(options *strictBootstrapOptions) harness.Case {
	return harness.Case{
		ID: "19f.17-context-user-bootstrap", Group: "strict-service-discovery", Kind: harness.Positive,
		RequiresFunc: func(features *discovery.Features) bool {
			return features.HasRealDNS && features.HasTLS && !features.AllowInsecure
		},
		SkipDetail: "real DNS with verified TLS is not available",
		Run: func(ctx context.Context, t *harness.T) error {
			opts := strictBootstrapOptions{}
			if options != nil {
				opts = *options
			}
			return strictBootstrapDeployedRun(ctx, t, opts)
		},
	}
}
