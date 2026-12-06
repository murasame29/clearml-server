// Command awsmock runs the STS mock and the SigV4 verifying proxy in one process so they share issued credentials.
package main

import (
	"flag"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/clearml/clearml-server/test/awsmock"
)

func main() {
	stsAddr := flag.String("sts-listen", ":4566", "STS mock listen address")
	proxyAddr := flag.String("proxy-listen", ":4567", "SigV4 proxy listen address")
	upstream := flag.String("upstream", "http://opensearch:9200", "service behind the SigV4 proxy")
	service := flag.String("service", "es", "SigV4 service name the proxy accepts")
	region := flag.String("region", "ap-northeast-1", "SigV4 region the proxy accepts")
	ttl := flag.Duration("ttl", 15*time.Minute, "lifetime of issued credentials")
	flag.Parse()

	target, err := url.Parse(*upstream)
	if err != nil {
		log.Fatalf("parse upstream: %v", err)
	}
	store := awsmock.NewStore(*ttl)
	verifier := &awsmock.Verifier{Store: store, Service: *service, Region: *region}

	stsMux := http.NewServeMux()
	stsMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	stsMux.Handle("POST /", store.STSHandler())
	go func() { log.Fatal(http.ListenAndServe(*stsAddr, stsMux)) }()

	proxyMux := http.NewServeMux()
	proxyMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	proxyMux.Handle("/", verifier.Proxy(target))
	log.Fatal(http.ListenAndServe(*proxyAddr, proxyMux))
}
