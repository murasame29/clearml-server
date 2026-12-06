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
	upstream := flag.String("upstream", "http://moto:5000", "moto base URL; also serves /moto-api/data.json")
	flag.Parse()
	u, err := url.Parse(*upstream)
	if err != nil {
		log.Fatal(err)
	}
	h := &sigv4proxy.Handler{
		Service: *service, Upstream: u, Secrets: mockkit.MotoSecrets(*upstream), AllowUnsignedSTSAssume: *service == "sts",
	}
	log.Fatal(http.ListenAndServe(*listen, h)) //nolint:gosec // test tool
}
