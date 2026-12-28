package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"most/core/api"
	"most/core/appserver"
)

type appServerOptions struct {
	listen, cert, key, tokenFile, device, profile, account string
}

func (opts *appServerOptions) bind(flags *flag.FlagSet) {
	flags.StringVar(&opts.listen, "app-listen", "", "enable private app HTTPS on a literal loopback IP and port")
	flags.StringVar(&opts.cert, "app-cert", "", "app HTTPS certificate file")
	flags.StringVar(&opts.key, "app-key", "", "app HTTPS certificate key file")
	flags.StringVar(&opts.tokenFile, "app-token-file", "", "file containing the enrolled device credential")
	flags.StringVar(&opts.device, "app-device", "", "enrolled device ID for this credential")
	flags.StringVar(&opts.profile, "app-profile", "", "stored profile ID authorized for this device")
	flags.StringVar(&opts.account, "app-account", "", "live chat account ID authorized for this device")
}

func (opts appServerOptions) requested() bool { return opts != (appServerOptions{}) }

func validAppListen(address string) bool {
	host, _, err := net.SplitHostPort(address)
	return err == nil && net.ParseIP(host).IsLoopback()
}

func readAppToken(path string) ([sha256.Size]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return [sha256.Size]byte{}, errors.New("app credential file must be a regular file with mode 0600")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 65))
	defer clear(raw)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if len(raw) > 64 {
		return [sha256.Size]byte{}, errors.New("app credential file is too large")
	}
	return appserver.TokenDigest(strings.TrimSpace(string(raw)))
}

func serveApp(dataDir string, opts appServerOptions, explicitData bool) error {
	if !explicitData || !validAppListen(opts.listen) || opts.cert == "" || opts.key == "" ||
		opts.tokenFile == "" || strings.TrimSpace(opts.device) != opts.device || opts.device == "" || len(opts.device) > 64 ||
		opts.profile == "" || opts.profile == "everything" || opts.account == "" {
		return errors.New("private app server requires an explicit data root, loopback address, TLS key pair and device grant")
	}
	digest, err := readAppToken(opts.tokenFile)
	if err != nil {
		return fmt.Errorf("app device credential: %w", err)
	}
	cert, err := tls.LoadX509KeyPair(opts.cert, opts.key)
	if err != nil {
		return fmt.Errorf("app TLS credentials: %w", err)
	}
	listener, err := net.Listen("tcp", opts.listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	openCtx, cancelOpen := context.WithTimeout(ctx, 5*time.Second)
	readInbox, closeInbox, err := api.OpenAppServerInbox(openCtx, dataDir, opts.profile, opts.account)
	cancelOpen()
	if err != nil {
		return err
	}
	defer closeInbox()
	server := &http.Server{Handler: appserver.ReadOnlyHandler(digest, api.Version, opts.device, readInbox),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}},
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second,
		IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8 << 10}
	fmt.Fprintln(os.Stderr, "Private app server listening on", listener.Addr())
	done := make(chan error, 1)
	go func() { done <- server.ServeTLS(listener, "", "") }()
	select {
	case err = <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if err = server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}
