package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"
)

const maxRequest = 8 << 20

// serve expects the listening socket as file descriptor 0 and the SHA-256 of the token on 3. The server
// never holds the token itself outside a request, so the agent cannot find it here.
func serve(configFile string) error {
	log.SetFlags(0)
	log.SetPrefix("mcp: ")
	hashFile := os.NewFile(3, "token hash")
	text, err := io.ReadAll(io.LimitReader(hashFile, 200))
	hashFile.Close()
	if err != nil {
		return err
	}
	hash, err := hex.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || len(hash) != sha256.Size {
		return errors.New("there is no token hash on file descriptor 3")
	}
	listener, err := net.FileListener(os.Stdin)
	if err != nil {
		return fmt.Errorf("there is no socket on file descriptor 0: %w", err)
	}
	unix.Umask(0o002)
	files := newTransfers(append([]folder{{agentFolder, true}}, extraFolders()...), jobDir, defaultTransferLimits)
	js, err := newJobs(configFile, jobDir, defaultLimits)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "OK") })
	mux.Handle("/mcp", guard(hash, mcpHandler(js, files)))
	mux.Handle(transferPath, files) // asks for a key of its own
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 32 << 10}
	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	go func() {
		<-stop.Done()
		_ = killBelow(os.Getpid(), nil)
		_ = server.Close()
	}()
	log.Printf("ready; the agent works in %s", strings.Join(allFolders(), ", "))
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	files.wait(3 * time.Second)
	return nil
}

func mcpHandler(js *jobs, files *transfers) http.Handler {
	plain, structured := newServer(js, files, false), newServer(js, files, true)
	handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		if values := r.Header.Values("Workspace-Results"); len(values) == 1 && values[0] == "structured" {
			return structured
		}
		return plain
	}, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: maxRequest,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Host", r.Host) // tools see only the headers, and Go keeps this one apart
		handler.ServeHTTP(w, r)
	})
}

func foreignOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	return err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, r.Host)
}

// guard lets a request through only with the right token. It reads no body before that.
//
// The right token always works, whatever others try, so nobody can lock the owner out. What stops guessing
// is the length of the token; the limit on failed tries keeps them from filling the log.
func guard(hash []byte, next http.Handler) http.Handler {
	failures := &bucket{tokens: 10, max: 10, every: 6 * time.Second}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if foreignOrigin(r) {
			http.Error(w, "Foreign Origin refused.", http.StatusForbidden)
			return
		}
		given := sha256.Sum256([]byte(bearer(r.Header)))
		if subtle.ConstantTimeCompare(given[:], hash) != 1 {
			allowed, missed := failures.take(time.Now())
			if !allowed {
				w.Header().Set("Retry-After", "6")
				http.Error(w, "Too many failed logins.", http.StatusTooManyRequests)
				return
			}
			log.Printf("refused a request without the right token (%d more since the last line)", missed)
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "MCP_TOKEN required as bearer token.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// bucket allows max events at once and then one per interval.
type bucket struct {
	mu     sync.Mutex
	tokens int
	max    int
	every  time.Duration
	last   time.Time
	missed int
}

func (b *bucket) take(now time.Time) (allowed bool, missed int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.last.IsZero() {
		b.last = now
	}
	if refill := int(now.Sub(b.last) / b.every); refill > 0 {
		b.tokens = min(b.tokens+refill, b.max)
		b.last = b.last.Add(time.Duration(refill) * b.every)
	}
	if b.tokens == 0 {
		b.missed++
		return false, 0
	}
	b.tokens--
	missed, b.missed = b.missed, 0
	return true, missed
}
