// pretend runs what internal/backup/pretend is as a server of its own, to try the backup out in a browser without an account anywhere.
//
//	go run ./tools/pretend cert.pem     https on :443 for all the names, with a certificate it makes; http on :8081 to say yes or no
//
// Attic needs SSL_CERT_FILE=cert.pem, and those names have to lead here (docker run --add-host).
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"github.com/pbarcio/attic/internal/backup/pretend"
)

var names = []string{"oauth2.googleapis.com", "www.googleapis.com", "www.dropbox.com", "api.dropboxapi.com", "content.dropboxapi.com", "login.microsoftonline.com", "graph.microsoft.com"}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("pretend cert.pem")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "pretend"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(240 * time.Hour), DNSNames: names,
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(os.Args[1], pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		log.Fatal(err)
	}
	d := pretend.New()
	say := http.NewServeMux()
	say.HandleFunc("/yes", func(w http.ResponseWriter, r *http.Request) { d.Yes(r.FormValue("kind")) })
	say.HandleFunc("/no", func(w http.ResponseWriter, r *http.Request) { d.No() })
	say.HandleFunc("/forget", func(w http.ResponseWriter, r *http.Request) { d.Forget() })
	say.HandleFunc("/off", func(w http.ResponseWriter, r *http.Request) {
		d.Set(func(d *pretend.Drives) { d.Off = r.FormValue("on") == "" })
	})
	say.HandleFunc("/count", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, d.Count(r.FormValue("kind"))) })
	say.HandleFunc("/open", func(w http.ResponseWriter, r *http.Request) {
		d.ServeHTTP(w, httptest.NewRequest("GET", r.FormValue("url"), nil))
	})
	go func() { log.Fatal(http.ListenAndServe(":8081", say)) }()
	s := &http.Server{Addr: ":443", Handler: d, TLSConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}}
	log.Fatal(s.ListenAndServeTLS("", ""))
}
