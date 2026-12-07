// Command sigv4proxy verifies SigV4 requests in front of moto; see test/awsmock/README.md.
package main

import (
	"flag"
	"log"
	"net/http"
	"net/url"

	"github.com/clearml/clearml-server/test/awsmock/mockkit"
	"github.com/clearml/clearml-server/test/awsmock/sigv4proxy"
)

func main() {
	listen := flag.String("listen", ":5001", "listen address")
	service := flag.String("service", "s3", "signing service name that requests must be scoped to (sts, s3, es)")
	upstream := flag.String("upstream", "http://moto:5000", "base URL requests are relayed to")
	moto := flag.String("moto", "", "moto base URL that serves /moto-api/data.json (default: -upstream)")
	region := flag.String("region", "", "accept only this signing region (default: any)")
	checkToken := flag.Bool("check-session-token", false, "require the session token moto issued with the access key")
	maxAge := flag.Duration("max-credential-age", 0, "reject an access key this long after it was first seen (0: never)")
	flag.Parse()
	if *moto == "" {
		*moto = *upstream
	}
	u, err := url.Parse(*upstream)
	if err != nil {
		log.Fatal(err)
	}
	h := &sigv4proxy.Handler{
		Service: *service, Upstream: u, Secrets: mockkit.MotoSecrets(*moto), AllowUnsignedSTSAssume: *service == "sts",
		Region: *region, MaxCredentialAge: *maxAge,
	}
	if *checkToken {
		h.SessionTokens = mockkit.MotoSessionTokens(*moto)
	}
	log.Fatal(http.ListenAndServe(*listen, h)) //nolint:gosec // test tool
}
