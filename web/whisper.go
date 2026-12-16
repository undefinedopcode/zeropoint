package web

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/websocket"
)

// Whisper recognizes speech with a go-whisper server
// (github.com/mutablelogic/go-whisper): its live transcription
// (GET /transcribe, a WebSocket), by one of the models it has pulled.
type Whisper struct {
	// API is the server's API: "http://localhost:8084/api".
	API string
	// Model is the model that transcribes; Languages are its languages
	// (two-letter codes; none: it isn't said, so any).
	Model     string
	Languages []string
}

// FindWhisper is the recognizer of the go-whisper server at
// $GOWHISPER_ADDR (else localhost:8084), by $GOWHISPER_MODEL or else
// the first model it's pulled that transcribes; nil if none answers
// within timeout, or it has no such model.
func FindWhisper(timeout time.Duration) *Whisper {
	addr := os.Getenv("GOWHISPER_ADDR")
	if addr == "" {
		addr = "localhost:8084"
	}
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	w, err := NewWhisper(ctx, strings.TrimSuffix(addr, "/")+"/api", os.Getenv("GOWHISPER_MODEL"))
	if err != nil {
		return nil
	}
	return w
}

// NewWhisper is the recognizer of the server whose API is api, by model
// ("": the first it's pulled that transcribes).
func NewWhisper(ctx context.Context, api, model string) (*Whisper, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", api+"/model?limit=1000", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("whisper: %s", resp.Status)
	}
	var list struct {
		Body []struct {
			ID           string    `json:"id"`
			Capabilities []string  `json:"capabilities"`
			Languages    []string  `json:"languages"`
			Path         string    `json:"path"`
			PulledAt     time.Time `json:"pulled_at"`
		} `json:"body"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("whisper: the models: %v", err)
	}
	for _, m := range list.Body {
		pulled := m.Path != "" || !m.PulledAt.IsZero()
		transcribes := false
		for _, c := range m.Capabilities {
			transcribes = transcribes || c == "transcribe"
		}
		if transcribes && (model == "" && pulled || m.ID == model) {
			return &Whisper{API: api, Model: m.ID, Languages: m.Languages}, nil
		}
	}
	return nil, errors.New("whisper: no model that transcribes")
}

// Available says whether it recognizes lang (BCP 47; "": whatever's
// spoken).
func (w *Whisper) Available(lang string) bool {
	if lang == "" || len(w.Languages) == 0 {
		return true
	}
	p, _, _ := strings.Cut(strings.ToLower(lang), "-")
	for _, l := range w.Languages {
		if strings.EqualFold(l, p) {
			return true
		}
	}
	return false
}

// Recognize streams audio to the server as 16-bit samples and tells
// phrase each segment it transcribes.
func (w *Whisper) Recognize(ctx context.Context, r RecognitionRequest, audio <-chan []float32, phrase func(text string)) error {
	u, err := url.Parse(w.API + "/transcribe")
	if err != nil {
		return err
	}
	u.Scheme = map[string]string{"https": "wss"}[u.Scheme]
	if u.Scheme == "" {
		u.Scheme = "ws"
	}
	q := url.Values{"model": {w.Model}}
	if p, _, _ := strings.Cut(strings.ToLower(r.Lang), "-"); p != "" && len(w.Languages) > 0 {
		q.Set("language", p)
	}
	if len(r.Phrases) > 0 {
		q.Set("prompt", strings.Join(r.Phrases, ", "))
	}
	u.RawQuery = q.Encode()
	// (the server's own origin: it takes no other)
	origin := strings.Replace(u.Scheme, "ws", "http", 1) + "://" + u.Host + "/"
	cfg, err := websocket.NewConfig(u.String(), origin)
	if err != nil {
		return err
	}
	conn, err := cfg.DialContext(ctx)
	if err != nil {
		return fmt.Errorf("whisper: %v", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// (its events: task, segment..., then done or error)
	result := make(chan error, 1)
	go func() {
		for {
			var msg string
			if err := websocket.Message.Receive(conn, &msg); err != nil {
				result <- fmt.Errorf("whisper: %v", err)
				return
			}
			var ev struct {
				Event string          `json:"event"`
				Data  json.RawMessage `json:"data"`
			}
			if json.Unmarshal([]byte(msg), &ev) != nil {
				continue
			}
			switch ev.Event {
			case "segment":
				var s struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(ev.Data, &s) == nil {
					if t := strings.TrimSpace(s.Text); t != "" {
						phrase(t)
					}
				}
			case "done":
				result <- nil
				return
			case "error":
				var e struct {
					Code   int    `json:"code"`
					Reason string `json:"reason"`
				}
				json.Unmarshal(ev.Data, &e)
				result <- fmt.Errorf("whisper: %d %s", e.Code, e.Reason)
				return
			}
		}
	}()
	var buf []byte
	for {
		select {
		case err := <-result:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		case pcm, ok := <-audio:
			if !ok {
				// (an empty message ends the audio)
				if err := websocket.Message.Send(conn, []byte{}); err != nil {
					return fmt.Errorf("whisper: %v", err)
				}
				audio = nil
				continue
			}
			buf = buf[:0]
			for _, v := range pcm {
				buf = binary.LittleEndian.AppendUint16(buf, uint16(int16(math.Round(float64(max(-1, min(1, v)))*32767))))
			}
			if len(buf) > 0 {
				if err := websocket.Message.Send(conn, buf); err != nil {
					return fmt.Errorf("whisper: %v", err)
				}
			}
		}
	}
}
