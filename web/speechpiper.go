package web

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// SystemSpeech is the system's speech synthesizer: Piper (its piper-tts
// program, run for each utterance, and the voices installed in
// /usr/share/piper-voices or $XDG_DATA_HOME/piper-voices), or nil when
// there's no Piper or no voice for it.
func SystemSpeech() SpeechSynthesizer {
	prog, err := exec.LookPath("piper-tts")
	if err != nil {
		if prog, err = exec.LookPath("piper"); err != nil {
			return nil
		}
	}
	dirs := []string{"/usr/share/piper-voices", "/usr/local/share/piper-voices"}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		dirs = append(dirs, filepath.Join(d, "piper-voices"))
	} else if h, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(h, ".local/share/piper-voices"))
	}
	p := NewPiper(prog, dirs...)
	if len(p.Voices()) == 0 {
		return nil
	}
	return p
}

// Piper speaks with Piper (a neural text to speech program): prog,
// with the voice models (each a .onnx and its .onnx.json) found under
// dirs.
type Piper struct {
	prog   string
	dirs   []string
	once   sync.Once
	voices []SpeechVoice
	models map[string]piperModel // by voice URI
}

type piperModel struct {
	path string
	rate int
}

// NewPiper is a Piper running prog, with the voices under dirs.
func NewPiper(prog string, dirs ...string) *Piper { return &Piper{prog: prog, dirs: dirs} }

// Voices are the voices found, by language then name: each model's
// (a model with many speakers speaks as its first).
func (p *Piper) Voices() []SpeechVoice {
	p.once.Do(p.scan)
	return p.voices
}

func (p *Piper) scan() {
	p.models = map[string]piperModel{}
	for _, d := range p.dirs {
		filepath.WalkDir(d, func(path string, de os.DirEntry, err error) error {
			if err != nil || de.IsDir() || !strings.HasSuffix(path, ".onnx") {
				return nil
			}
			data, err := os.ReadFile(path + ".json")
			if err != nil {
				return nil
			}
			var cfg struct {
				Audio struct {
					SampleRate int    `json:"sample_rate"`
					Quality    string `json:"quality"`
				} `json:"audio"`
				Language struct {
					Code string `json:"code"`
				} `json:"language"`
				Dataset string `json:"dataset"`
			}
			if json.Unmarshal(data, &cfg) != nil || cfg.Audio.SampleRate <= 0 || cfg.Language.Code == "" {
				return nil
			}
			id := strings.TrimSuffix(filepath.Base(path), ".onnx")
			uri := "piper:" + id
			if _, dup := p.models[uri]; dup {
				return nil
			}
			name := cfg.Dataset
			if name == "" {
				name = id
			}
			name = strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "_", " ")
			lang := strings.ReplaceAll(cfg.Language.Code, "_", "-")
			label := "Piper " + name + " (" + lang
			if cfg.Audio.Quality != "" {
				label += ", " + cfg.Audio.Quality
			}
			p.models[uri] = piperModel{path: path, rate: cfg.Audio.SampleRate}
			p.voices = append(p.voices, SpeechVoice{URI: uri, Name: label + ")", Lang: lang, Local: true})
			return nil
		})
	}
	// (by language, then name; of a voice's qualities, medium first)
	q := map[string]int{"medium": 0, "high": 1, "low": 2, "x_low": 3}
	sort.SliceStable(p.voices, func(i, j int) bool {
		a, b := p.voices[i], p.voices[j]
		if a.Lang != b.Lang {
			return a.Lang < b.Lang
		}
		an, aq, _ := strings.Cut(strings.TrimPrefix(a.URI, "piper:"+strings.ReplaceAll(a.Lang, "-", "_")+"-"), "-")
		bn, bq, _ := strings.Cut(strings.TrimPrefix(b.URI, "piper:"+strings.ReplaceAll(b.Lang, "-", "_")+"-"), "-")
		if an != bn {
			return an < bn
		}
		return q[aq] < q[bq]
	})
}

// Synthesize runs Piper on text, its raw 16-bit output read as samples.
func (p *Piper) Synthesize(ctx context.Context, text, voice string, rate float64) ([]float32, int, error) {
	p.once.Do(p.scan)
	m, ok := p.models[voice]
	if !ok {
		return nil, 0, errors.New("piper: no voice " + voice)
	}
	// (one line: Piper speaks each line by itself)
	text = strings.Join(strings.Fields(text), " ")
	cmd := exec.CommandContext(ctx, p.prog, "-m", m.path, "--output-raw",
		"--length-scale", strconv.FormatFloat(1/max(0.1, min(10, rate)), 'f', 3, 64))
	cmd.Stdin = strings.NewReader(text + "\n")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}
		return nil, 0, fmt.Errorf("piper: %v: %s", err, msg)
	}
	b := out.Bytes()
	pcm := make([]float32, len(b)/2)
	for i := range pcm {
		pcm[i] = float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	return pcm, m.rate, nil
}
