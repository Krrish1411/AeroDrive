package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
)

func startTrackedAutoMount(ctx context.Context, wg *sync.WaitGroup, mountFn func(string) error) {
	if mountFn == nil || ctx.Err() != nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if ctx.Err() != nil {
			return
		}
		if mErr := mountFn(""); mErr != nil {
			log.Printf("aerodrive: auto-mount on startup skipped: %v", mErr)
			return
		}
		log.Printf("aerodrive: auto-mounted drive on startup")
	}()
}

func emitReadyLine(addr net.Addr, fallbackPort int, token, version string) {
	tcpAddr, _ := addr.(*net.TCPAddr)
	boundPort := fallbackPort
	if tcpAddr != nil {
		boundPort = tcpAddr.Port
	}
	payload := map[string]any{
		"event":   "AERODRIVE_READY",
		"url":     "http://" + addr.String(),
		"port":    boundPort,
		"version": version,
	}
	// Only include plaintext launch token when explicitly expected by a parent wrapper
	// (never leak it into interactive TTY/systemd logs when AERODRIVE_SUPPRESS_STDOUT_TOKEN=1).
	if os.Getenv("AERODRIVE_SUPPRESS_STDOUT_TOKEN") != "1" {
		payload["token"] = token
	}
	readyLine, _ := json.Marshal(payload)
	fmt.Println(string(readyLine))
}
