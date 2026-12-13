package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Note struct {
	ID        int       `json:"id"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

var notesMu sync.Mutex

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	hostname, _ := os.Hostname()
	writeJSON(w, http.StatusOK, map[string]any{
		"message":  getEnv("APP_MESSAGE", "Hello from Docker + Go!"),
		"env":      getEnv("APP_ENV", "development"),
		"hostname": hostname,
		"time":     time.Now().Format(time.RFC3339),
	})
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleNotes(dataDir string) http.HandlerFunc {
	notesFile := filepath.Join(dataDir, "notes.json")

	return func(w http.ResponseWriter, r *http.Request) {
		notesMu.Lock()
		defer notesMu.Unlock()

		var notes []Note
		if raw, err := os.ReadFile(notesFile); err == nil {
			_ = json.Unmarshal(raw, &notes)
		}

		switch r.Method {
		case http.MethodGet:
			if notes == nil {
				notes = []Note{}
			}
			writeJSON(w, http.StatusOK, notes)

		case http.MethodPost:
			var body struct {
				Text string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Text) == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "field 'text' is required"})
				return
			}
			note := Note{
				ID:        len(notes) + 1,
				Text:      strings.TrimSpace(body.Text),
				CreatedAt: time.Now(),
			}
			notes = append(notes, note)

			if err := os.MkdirAll(dataDir, 0o755); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			raw, _ := json.MarshalIndent(notes, "", "  ")
			if err := os.WriteFile(notesFile, raw, 0o644); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusCreated, note)

		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		}
	}
}

// incrRedis sends a raw RESP "INCR visits" command over TCP so we need zero external dependencies.
func incrRedis(addr string) (string, error) {
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()

	_, err = fmt.Fprintf(conn, "*2\r\n$4\r\nINCR\r\n$6\r\nvisits\r\n")
	if err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.TrimPrefix(line, ":")), nil
}

func handleVisits(w http.ResponseWriter, r *http.Request) {
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "REDIS_ADDR is not set (run with Redis to practice Docker networking!)",
		})
		return
	}
	count, err := incrRedis(redisAddr)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"visits": count, "redis": redisAddr})
}

func newMux(dataDir string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleRoot)
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/notes", handleNotes(dataDir))
	mux.HandleFunc("/visits", handleVisits)
	return mux
}

func main() {
	port := getEnv("PORT", "8080")
	dataDir := getEnv("DATA_DIR", "./data")

	log.Printf("Server listening on :%s (DATA_DIR=%s)", port, dataDir)
	if err := http.ListenAndServe(":"+port, newMux(dataDir)); err != nil {
		log.Fatal(err)
	}
}
