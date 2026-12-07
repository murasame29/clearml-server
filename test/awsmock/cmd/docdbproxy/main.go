// Command docdbproxy runs the MONGODB-AWS verifying proxy; see test/awsmock/README.md.
package main

import (
	"crypto/tls"
	"flag"
	"log"
	"net"
	"os"
	"strings"

	"github.com/clearml/clearml-server/test/awsmock/docdbproxy"
	"github.com/clearml/clearml-server/test/awsmock/mockkit"
)

func main() {
	listen := flag.String("listen", ":27017", "listen address")
	backend := flag.String("backend", "mongo:27017", "plain mongod address")
	stsURL := flag.String("sts-url", "http://moto:5000", "STS mock base URL")
	stsHost := flag.String("sts-host", "sts.ap-northeast-1.amazonaws.com", "STS host announced to clients")
	allow := flag.String("allow-arn", "", "comma separated IAM role ARNs that may log in")
	caOut := flag.String("ca-out", "", "write the self-signed CA PEM here and serve TLS")
	hosts := flag.String("tls-hosts", "localhost,127.0.0.1,docdbproxy", "TLS certificate host names")
	flag.Parse()

	srv := &docdbproxy.Server{Backend: *backend, STSURL: *stsURL, STSHost: *stsHost, AllowedRoleARNs: strings.Split(*allow, ",")}
	if *caOut != "" {
		cert, ca, err := mockkit.SelfSignedTLS(strings.Split(*hosts, ",")...)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(*caOut, ca, 0o644); err != nil { //nolint:gosec // public CA certificate
			log.Fatal(err)
		}
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(srv.Serve(l))
}
