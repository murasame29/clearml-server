// Command valkeyproxy runs the ElastiCache IAM verifying proxy; see test/awsmock/README.md.
package main

import (
	"crypto/tls"
	"flag"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/clearml/clearml-server/test/awsmock/mockkit"
	"github.com/clearml/clearml-server/test/awsmock/valkeyproxy"
)

func main() {
	listen := flag.String("listen", ":6379", "listen address")
	backend := flag.String("backend", "valkey:6379", "plain valkey address")
	moto := flag.String("moto-url", "http://moto:5000", "STS mock base URL used to look up secrets")
	caches := flag.String("cache-names", "clearml-cache", "comma separated lower-case cache names")
	user := flag.String("user", "clearml", "IAM-enabled user")
	region := flag.String("region", "ap-northeast-1", "signing region")
	serverless := flag.Bool("serverless", false, "expect serverless cache tokens")
	maxAge := flag.Duration("max-conn-age", 12*time.Hour, "drop connections after this age unless re-authenticated")
	caOut := flag.String("ca-out", "/ca/valkey-ca.pem", "write the self-signed CA PEM here")
	hosts := flag.String("tls-hosts", "localhost,127.0.0.1,valkeyproxy", "TLS certificate host names")
	flag.Parse()

	cert, ca, err := mockkit.SelfSignedTLS(strings.Split(*hosts, ",")...)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*caOut, ca, 0o644); err != nil { //nolint:gosec // public CA certificate
		log.Fatal(err)
	}
	srv := &valkeyproxy.Server{
		Backend: *backend, TLS: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		Secrets: mockkit.MotoSecrets(*moto), CacheNames: strings.Split(*caches, ","), User: *user, Region: *region,
		Serverless: *serverless, MaxConnAge: *maxAge,
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(srv.Serve(l))
}
