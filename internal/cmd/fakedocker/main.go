// Command fakedocker serves a demo Docker Engine API from an embedded dataset,
// so ballast can be shown without a real daemon. Deletions change the
// in-memory state; nothing touches the host.
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"
)

//go:embed demo.json
var demo []byte

func main() {
	addr := flag.String("addr", "127.0.0.1:2399", "address to listen on")
	dfDelay := flag.Duration("df-delay", 0, "delay before /system/df answers, to show the scan")
	flag.Parse()
	d, err := newDaemon(demo, time.Now())
	if err != nil {
		log.Fatal(err)
	}
	d.dfDelay = *dfDelay
	fmt.Printf("fake Docker daemon listening on %s, run: ballast --host tcp://%s\n", *addr, *addr)
	log.Fatal(http.ListenAndServe(*addr, d.handler()))
}
