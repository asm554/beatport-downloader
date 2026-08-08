package main

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"unspok3n/beatportdl/config"
)

const (
	configFilename = "beatportdl-config.yml"
	cacheFilename  = "beatportdl-credentials.json"

	oauthClientID    = "eHToND3lsv1Xdpa645DdF4wwBUceBniuKPT2dUB1"
	authorizeURL     = "https://api.beatport.com/v4/auth/o/authorize/"
	oauthRedirectURI = "https://api.beatport.com/v4/auth/o/post-message/?target=https://api.beatport.com"
	defaultBaseURL   = "http://127.0.0.1:18080"
)

const legacyPageHTML = `<!doctype html>
<html lang="de">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>BeatportDL Web UI</title>
  <style>
    :root {
      --bg: #f4efe6;
      --panel: #fffdf9;
      --text: #1f1d1a;
      --accent: #0b7285;
      --accent-2: #e67700;
      --border: #d8cfbf;
      --muted: #5f5a52;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      font-family: "Avenir Next", "Segoe UI", sans-serif;
      color: var(--text);
      background:
        radial-gradient(circle at 15% 10%, #fff4d6 0%, transparent 35%),
        radial-gradient(circle at 85% 90%, #d9f0ff 0%, transparent 35%),
        var(--bg);
    }
    .wrap {
      max-width: 920px;
      margin: 36px auto;
      padding: 0 18px;
    }
    .panel {
      border: 1px solid var(--border);
      border-radius: 14px;
      background: var(--panel);
      box-shadow: 0 8px 24px rgba(0, 0, 0, 0.06);
      padding: 20px;
    }
    h1 {
      margin: 0 0 8px;
      font-size: 1.6rem;
      letter-spacing: 0.02em;
    }
    p { margin: 0 0 14px; }
    .steps {
      display: flex;
      gap: 8px;
      margin: 8px 0 14px;
      flex-wrap: wrap;
    }
    .chip {
      padding: 6px 10px;
      border-radius: 999px;
      font-size: 0.84rem;
      border: 1px solid var(--border);
      color: var(--muted);
      background: #fff;
    }
    .chip.active {
      border-color: var(--accent);
      color: #fff;
      background: var(--accent);
    }
    label {
      display: block;
      font-weight: 600;
      margin-bottom: 8px;
      margin-top: 12px;
    }
    textarea, input {
      width: 100%;
      border-radius: 10px;
      border: 1px solid var(--border);
      padding: 12px;
      background: #fff;
    }
    input {
      font: 14px/1.4 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    }
    textarea {
      min-height: 170px;
      font: 14px/1.45 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
      resize: vertical;
    }
    .row {
      display: flex;
      gap: 10px;
      align-items: center;
      margin-top: 14px;
      flex-wrap: wrap;
    }
    button {
      border: 0;
      border-radius: 10px;
      padding: 11px 14px;
      font-weight: 700;
      color: #fff;
      background: linear-gradient(135deg, var(--accent), #1098ad);
      cursor: pointer;
    }
    button.secondary {
      background: #6c757d;
    }
    button:hover { filter: brightness(0.97); }
    button:disabled {
      cursor: not-allowed;
      opacity: 0.55;
    }
    .status {
      font-size: 0.94rem;
      color: #3d3a35;
    }
    .status.err { color: #a61e4d; }
    .status.ok { color: #2b8a3e; }
    .meta {
      margin-top: 8px;
      font-size: 0.86rem;
      color: var(--muted);
      word-break: break-all;
    }
    .output {
      margin-top: 16px;
      border-radius: 10px;
      border: 1px solid var(--border);
      background: #1c1f24;
      color: #f2f2f2;
      padding: 12px;
      min-height: 230px;
      white-space: pre-wrap;
      font: 13px/1.45 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
      overflow: auto;
    }
    .warn {
      margin-top: 12px;
      border-left: 4px solid var(--accent-2);
      padding: 8px 10px;
      background: #fff6e6;
      border-radius: 6px;
      font-size: 0.9rem;
    }
    .hidden { display: none; }
  </style>
</head>
<body>
  <div class="wrap">
    <div class="panel">
      <h1>BeatportDL Frontend</h1>
      <p>Ablauf: URL eingeben -> weiter -> OAuth Login (oder Token) -> starten.</p>

      <div class="steps">
        <div id="chip1" class="chip active">1. URL</div>
        <div id="chip2" class="chip">2. Auth</div>
        <div id="chip3" class="chip">3. Download</div>
      </div>

      <section id="step1">
        <label for="input">Beatport URL(s) / Suchanfragen</label>
        <textarea id="input" placeholder="https://www.beatport.com/track/...\nhttps://www.beatport.com/release/..."></textarea>
        <div class="row">
          <button id="nextBtn">Weiter</button>
        </div>
      </section>

      <section id="step2" class="hidden">
        <label for="token">Access Token (manuell aus DevTools)</label>
        <input id="token" type="password" placeholder="eyJhbGciOi..." autocomplete="off" />

        <div id="oauthUrlBox" class="hidden">
          <label for="oauthUrl" style="margin-top:16px">Nach dem Login: URL aus der Adressleiste hier einfügen</label>
          <input id="oauthUrl" type="text" placeholder="https://api.beatport.com/v4/auth/o/post-message/?code=..." autocomplete="off" />
          <div class="row">
            <button id="oauthSubmitBtn" type="button">Token holen</button>
            <span id="oauthUrlStatus" class="status"></span>
          </div>
        </div>

        <div class="row">
          <button id="oauthBtn" type="button">Beatport Login</button>
          <button id="backBtn" class="secondary">Zurück</button>
          <button id="runBtn">Run starten</button>
          <span id="status" class="status"></span>
        </div>
      </section>

      <div id="meta" class="meta"></div>
      <div class="warn">Hinweis: Token wird pro Run in eine temporaere Config geschrieben.</div>
      <pre id="output" class="output"></pre>
    </div>
  </div>
  <script>
    const chip1 = document.getElementById("chip1");
    const chip2 = document.getElementById("chip2");
    const chip3 = document.getElementById("chip3");
    const step1 = document.getElementById("step1");
    const step2 = document.getElementById("step2");

    const nextBtn = document.getElementById("nextBtn");
    const backBtn = document.getElementById("backBtn");
    const runBtn = document.getElementById("runBtn");
    const oauthBtn = document.getElementById("oauthBtn");
    const oauthUrlBox = document.getElementById("oauthUrlBox");
    const oauthUrlEl = document.getElementById("oauthUrl");
    const oauthSubmitBtn = document.getElementById("oauthSubmitBtn");
    const oauthUrlStatus = document.getElementById("oauthUrlStatus");
    const statusEl = document.getElementById("status");
    const metaEl = document.getElementById("meta");
    const outEl = document.getElementById("output");
    const inputEl = document.getElementById("input");
    const tokenEl = document.getElementById("token");

    const savedToken = localStorage.getItem("beatportdl_token");
    if (savedToken) {
      tokenEl.value = savedToken;
    }

    function setStatus(msg, kind) {
      statusEl.textContent = msg || "";
      statusEl.className = "status" + (kind ? " " + kind : "");
    }

    function setOauthUrlStatus(msg, kind) {
      oauthUrlStatus.textContent = msg || "";
      oauthUrlStatus.className = "status" + (kind ? " " + kind : "");
    }

    function setStep(step) {
      chip1.classList.toggle("active", step === 1);
      chip2.classList.toggle("active", step === 2);
      chip3.classList.toggle("active", step === 3);
      step1.classList.toggle("hidden", step !== 1);
      step2.classList.toggle("hidden", step === 1);
    }

    function hasInputLines() {
      const lines = (inputEl.value || "").split("\n").map(s => s.trim()).filter(Boolean);
      return lines.length > 0;
    }

    function normalizeToken(raw) {
      let t = (raw || "").trim();
      if (!t) return "";
      let lower = t.toLowerCase();
      if (lower.startsWith("authorization")) {
        t = t.slice("authorization".length).trim();
        lower = t.toLowerCase();
      }
      if (lower.startsWith("bearer ")) {
        t = t.slice(7).trim();
      }
      return t;
    }

    async function loadMeta() {
      const res = await fetch("/api/binary");
      const data = await res.json();
      if (!res.ok) {
        setStatus(data.error || "Konnte Konfiguration nicht laden.", "err");
        nextBtn.disabled = true;
        runBtn.disabled = true;
        oauthBtn.disabled = true;
        return;
      }
      metaEl.textContent = "CLI: " + data.binary + " | Config: " + data.config;
    }

    oauthBtn.addEventListener("click", async () => {
      setStatus("", "");
      try {
        const res = await fetch("/api/oauth/start", { method: "POST" });
        const data = await res.json();
        if (!res.ok || !data.url) {
          setStatus(data.error || "Login konnte nicht gestartet werden.", "err");
          return;
        }
        window.open(data.url, "_blank", "noopener,noreferrer");
        oauthUrlBox.classList.remove("hidden");
        oauthUrlEl.value = "";
        setOauthUrlStatus("Browser-Fenster geöffnet. Nach dem Login die URL kopieren und oben einfügen.", "");
        oauthUrlEl.focus();
      } catch (e) {
        setStatus("Fehler: " + e.message, "err");
      }
    });

    oauthSubmitBtn.addEventListener("click", async () => {
      const pastedUrl = oauthUrlEl.value.trim();
      if (!pastedUrl) {
        setOauthUrlStatus("Bitte zuerst die URL einfügen.", "err");
        return;
      }
      oauthSubmitBtn.disabled = true;
      setOauthUrlStatus("Token wird geholt...", "");
      try {
        const res = await fetch("/api/oauth/exchange", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ url: pastedUrl })
        });
        const data = await res.json();
        if (!res.ok || !data.access_token) {
          setOauthUrlStatus(data.error || "Token konnte nicht geholt werden.", "err");
          return;
        }
        tokenEl.value = data.access_token;
        localStorage.setItem("beatportdl_token", data.access_token);
        oauthUrlBox.classList.add("hidden");
        setStatus("Login erfolgreich. Token übernommen.", "ok");
      } catch (e) {
        setOauthUrlStatus("Fehler: " + e.message, "err");
      } finally {
        oauthSubmitBtn.disabled = false;
      }
    });

    nextBtn.addEventListener("click", () => {
      if (!hasInputLines()) {
        setStatus("Bitte zuerst mindestens eine URL eingeben.", "err");
        return;
      }
      setStatus("", "");
      setStep(2);
    });

    backBtn.addEventListener("click", () => {
      setStatus("", "");
      setStep(1);
    });

    runBtn.addEventListener("click", async () => {
      const input = inputEl.value || "";
      const accessToken = normalizeToken(tokenEl.value || "");
      tokenEl.value = accessToken;
      if (accessToken) {
        localStorage.setItem("beatportdl_token", accessToken);
      }
      outEl.textContent = "";

      if (!hasInputLines()) {
        setStatus("Bitte mindestens eine URL eingeben.", "err");
        setStep(1);
        return;
      }

      if (!accessToken) {
        setStatus("Bitte zuerst OAuth machen oder Token einfuegen.", "err");
        return;
      }

      setStatus("Laeuft...", "");
      nextBtn.disabled = true;
      backBtn.disabled = true;
      runBtn.disabled = true;
      oauthBtn.disabled = true;
      try {
        const res = await fetch("/api/run", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ input, access_token: accessToken })
        });
        const data = await res.json();
        if (!res.ok) {
          setStatus(data.error || "Fehler beim Start.", "err");
          outEl.textContent = data.output || "";
          return;
        }
        setStep(3);
        setStatus(data.success ? "Run abgeschlossen." : "Run mit Fehler beendet.", data.success ? "ok" : "err");
        outEl.textContent = data.output || "(Keine Ausgabe)";
      } catch (e) {
        setStatus("Netzwerkfehler: " + e.message, "err");
      } finally {
        nextBtn.disabled = false;
        backBtn.disabled = false;
        runBtn.disabled = false;
        oauthBtn.disabled = false;
      }
    });

    setStep(1);
    loadMeta().catch((e) => setStatus("Init-Fehler: " + e.message, "err"));
  </script>
</body>
</html>`

//go:embed ui.html
var pageHTML string

type oauthSession struct {
	Verifier string
	State    string
	Expiry   time.Time
}

type server struct {
	binary     string
	configPath string
	baseURL    string
	busy       chan struct{}

	oauthMu      sync.Mutex
	oauthPending *oauthSession
}

type runRequest struct {
	Input       string `json:"input"`
	AccessToken string `json:"access_token"`
	Mode        string `json:"mode"`
	Quality     string `json:"quality"`
}

type runResponse struct {
	Success bool   `json:"success"`
	Output  string `json:"output,omitempty"`
	Error   string `json:"error,omitempty"`
}

type oauthStartResponse struct {
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

func main() {
	root, err := os.Getwd()
	if err != nil {
		log.Fatalf("get cwd: %v", err)
	}

	binary, err := resolveBinary(root)
	if err != nil {
		log.Fatalf("resolve binary: %v", err)
	}

	configPath, err := resolveConfigPath(binary)
	if err != nil {
		log.Fatalf("resolve config: %v", err)
	}

	baseURL := defaultBaseURL
	if env := strings.TrimSpace(os.Getenv("BEATPORTDL_WEB_BASE_URL")); env != "" {
		baseURL = strings.TrimRight(env, "/")
	}

	s := &server{
		binary:     binary,
		configPath: configPath,
		baseURL:    baseURL,
		busy:       make(chan struct{}, 1),
	}
	s.busy <- struct{}{}

	http.HandleFunc("/", s.handleIndex)
	http.HandleFunc("/api/binary", s.handleBinary)
	http.HandleFunc("/api/run", s.handleRun)
	http.HandleFunc("/api/oauth/start", s.handleOAuthStart)
	http.HandleFunc("/api/oauth/exchange", s.handleOAuthExchange)

	addr := strings.TrimPrefix(baseURL, "http://")
	log.Printf("BeatportDL Web UI auf %s", baseURL)
	log.Printf("CLI Binary: %s", binary)
	log.Printf("Basis-Config: %s", configPath)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(pageHTML))
}

func (s *server) handleBinary(w http.ResponseWriter, _ *http.Request) {
	meta := map[string]string{"binary": s.binary, "config": s.configPath}
	if cfg, err := config.Parse(s.configPath); err == nil {
		meta["downloads_directory"] = datedDownloadsDirectory(cfg.DownloadsDirectory, time.Now())
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *server) handleOAuthStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, oauthStartResponse{Error: "Nur POST ist erlaubt."})
		return
	}

	verifier, err := randomString(64)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, oauthStartResponse{Error: "PKCE verifier konnte nicht erstellt werden."})
		return
	}
	state, err := randomString(32)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, oauthStartResponse{Error: "State konnte nicht erstellt werden."})
		return
	}

	params := url.Values{}
	params.Set("client_id", oauthClientID)
	params.Set("response_type", "code")
	params.Set("redirect_uri", oauthRedirectURI)
	params.Set("code_challenge", pkceChallenge(verifier))
	params.Set("code_challenge_method", "S256")
	params.Set("state", state)

	authURL := authorizeURL + "?" + params.Encode()

	s.oauthMu.Lock()
	s.oauthPending = &oauthSession{
		Verifier: verifier,
		State:    state,
		Expiry:   time.Now().Add(10 * time.Minute),
	}
	s.oauthMu.Unlock()

	writeJSON(w, http.StatusOK, oauthStartResponse{URL: authURL})
}

type oauthExchangeRequest struct {
	URL string `json:"url"`
}

type oauthExchangeResponse struct {
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresIn    int64  `json:"expires_in,omitempty"`
	Error        string `json:"error,omitempty"`
}

func (s *server) handleOAuthExchange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, oauthExchangeResponse{Error: "Nur POST ist erlaubt."})
		return
	}

	var req oauthExchangeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, oauthExchangeResponse{Error: "Ungültiger JSON-Body."})
		return
	}

	parsed, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, oauthExchangeResponse{Error: "URL konnte nicht geparst werden."})
		return
	}
	code := parsed.Query().Get("code")
	if code == "" {
		writeJSON(w, http.StatusBadRequest, oauthExchangeResponse{Error: "Kein 'code' in der URL gefunden. Bitte die vollständige URL nach dem Login einfügen."})
		return
	}

	s.oauthMu.Lock()
	pending := s.oauthPending
	s.oauthMu.Unlock()

	if pending == nil {
		writeJSON(w, http.StatusBadRequest, oauthExchangeResponse{Error: "Keine aktive Login-Session. Bitte zuerst auf 'Beatport Login' klicken."})
		return
	}
	if time.Now().After(pending.Expiry) {
		writeJSON(w, http.StatusBadRequest, oauthExchangeResponse{Error: "Login-Session abgelaufen. Bitte erneut auf 'Beatport Login' klicken."})
		return
	}

	tokens, err := exchangeCodeForToken(code, pending.Verifier, oauthRedirectURI)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, oauthExchangeResponse{Error: "Token-Exchange fehlgeschlagen: " + err.Error()})
		return
	}

	s.oauthMu.Lock()
	s.oauthPending = nil
	s.oauthMu.Unlock()

	writeJSON(w, http.StatusOK, oauthExchangeResponse{
		AccessToken:  tokens.AccessToken,
		RefreshToken: tokens.RefreshToken,
		ExpiresIn:    tokens.ExpiresIn,
	})
}

func exchangeCodeForToken(code, verifier, redirectURI string) (*tokenResponse, error) {
	values := url.Values{}
	values.Set("grant_type", "authorization_code")
	values.Set("client_id", oauthClientID)
	values.Set("code", code)
	values.Set("code_verifier", verifier)
	values.Set("redirect_uri", redirectURI)

	endpoints := []string{
		"https://account.beatport.com/o/token/",
		"https://api.beatport.com/v4/auth/o/token/",
	}

	var lastErr error
	client := &http.Client{Timeout: 20 * time.Second}
	for _, endpoint := range endpoints {
		req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(values.Encode()))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		res, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			lastErr = fmt.Errorf("%s -> %d: %s", endpoint, res.StatusCode, strings.TrimSpace(string(body)))
			continue
		}

		var token tokenResponse
		if err := json.Unmarshal(body, &token); err != nil {
			lastErr = err
			continue
		}
		if token.AccessToken == "" {
			lastErr = errors.New("oauth exchange ohne access_token")
			continue
		}
		return &token, nil
	}

	if lastErr == nil {
		lastErr = errors.New("oauth token exchange fehlgeschlagen")
	}
	return nil, lastErr
}

func (s *server) handleRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, runResponse{Error: "Nur POST ist erlaubt."})
		return
	}

	var req runRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, runResponse{Error: "Ungueltiger JSON-Body."})
		return
	}

	accessToken := normalizeAccessToken(req.AccessToken)
	if accessToken == "" {
		writeJSON(w, http.StatusBadRequest, runResponse{Error: "Bitte access_token angeben."})
		return
	}
	if !looksLikeJWT(accessToken) {
		writeJSON(w, http.StatusBadRequest, runResponse{Error: "Token-Format ungueltig. Bitte nur den JWT Token (ohne 'Bearer') einfuegen."})
		return
	}
	if exp, ok := jwtExpUnix(accessToken); ok && time.Now().Unix() >= exp-30 {
		writeJSON(w, http.StatusBadRequest, runResponse{Error: "Token ist abgelaufen oder laeuft in weniger als 30s ab. Bitte neuen Token holen."})
		return
	}

	input := strings.TrimSpace(req.Input)
	if input == "" {
		writeJSON(w, http.StatusBadRequest, runResponse{Error: "Bitte einen YouTube-Link oder eine Trackliste eingeben."})
		return
	}

	mode := strings.TrimSpace(req.Mode)
	if mode != "youtube" && mode != "tracklist" {
		writeJSON(w, http.StatusBadRequest, runResponse{Error: "Unbekannter Quellentyp."})
		return
	}

	quality := strings.TrimSpace(req.Quality)
	switch quality {
	case "medium-hls", "medium", "high", "lossless":
	default:
		writeJSON(w, http.StatusBadRequest, runResponse{Error: "Unbekannte Audioqualität."})
		return
	}

	select {
	case <-s.busy:
		defer func() { s.busy <- struct{}{} }()
	default:
		writeJSON(w, http.StatusConflict, runResponse{Error: "Ein Run laeuft bereits. Bitte warten."})
		return
	}

	runDir, cleanup, err := s.prepareRunDir(accessToken)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, runResponse{Error: fmt.Sprintf("Run-Setup fehlgeschlagen: %v", err)})
		return
	}
	defer cleanup()

	cmdArgs := []string{"-q", "-quality", quality}
	if mode == "tracklist" {
		trackListPath := filepath.Join(runDir, "tracklist.txt")
		if err := os.WriteFile(trackListPath, []byte(input+"\n"), 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, runResponse{Error: fmt.Sprintf("Trackliste konnte nicht vorbereitet werden: %v", err)})
			return
		}
		cmdArgs = append(cmdArgs, "-tracklist", "-tracklist-file", trackListPath)
	} else {
		args := splitLines(input)
		cmdArgs = append(cmdArgs, args...)
	}
	cmd := exec.CommandContext(r.Context(), s.binary, cmdArgs...)
	cmd.Dir = runDir

	out, err := cmd.CombinedOutput()
	res := runResponse{Success: err == nil, Output: string(out)}
	if err != nil {
		res.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *server) prepareRunDir(accessToken string) (string, func(), error) {
	baseCfg, err := config.Parse(s.configPath)
	if err != nil {
		return "", nil, err
	}

	baseCfg.AccessToken = accessToken
	baseCfg.RefreshToken = ""
	baseCfg.TokenExpiresAt = 0
	baseCfg.DownloadsDirectory = datedDownloadsDirectory(baseCfg.DownloadsDirectory, time.Now())

	tmpDir, err := os.MkdirTemp("", "beatportdl-web-run-")
	if err != nil {
		return "", nil, err
	}

	cleanup := func() {
		_ = os.RemoveAll(tmpDir)
	}

	cfgPath := filepath.Join(tmpDir, configFilename)
	if err := baseCfg.Save(cfgPath); err != nil {
		cleanup()
		return "", nil, err
	}

	cachePath := filepath.Join(tmpDir, cacheFilename)
	if err := os.WriteFile(cachePath, []byte("{}"), 0600); err != nil {
		cleanup()
		return "", nil, err
	}

	return tmpDir, cleanup, nil
}

func datedDownloadsDirectory(configured string, now time.Time) string {
	configured = filepath.Clean(strings.TrimSpace(configured))
	if configured == "." || configured == "" {
		return configured
	}
	today := now.Format("2006-01-02")
	if _, err := time.Parse("2006-01-02", filepath.Base(configured)); err == nil {
		return filepath.Join(filepath.Dir(configured), today)
	}
	return filepath.Join(configured, today)
}

func resolveBinary(root string) (string, error) {
	candidates := []string{
		filepath.Join(root, "bin", "beatportdl"),
		filepath.Join(root, "bin", "beatportdl-"+runtime.GOOS+"-"+runtime.GOARCH),
		filepath.Join(root, "bin", "beatportdl-darwin-arm64"),
		filepath.Join(root, "bin", "beatportdl-darwin-amd64"),
		filepath.Join(root, "bin", "beatportdl-linux-amd64"),
		filepath.Join(root, "bin", "beatportdl-linux-arm64"),
		filepath.Join(root, "bin", "beatportdl-windows-amd64.exe"),
	}

	for _, c := range candidates {
		info, err := os.Stat(c)
		if err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", errors.New("kein beatportdl binary in ./bin gefunden")
}

func resolveConfigPath(binaryPath string) (string, error) {
	binDir := filepath.Dir(binaryPath)
	candidates := []string{
		filepath.Join(binDir, configFilename),
		filepath.Join(filepath.Dir(binDir), configFilename),
	}
	for _, c := range candidates {
		info, err := os.Stat(c)
		if err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("keine %s gefunden", configFilename)
}

func splitLines(s string) []string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func normalizeAccessToken(raw string) string {
	token := strings.TrimSpace(raw)
	if token == "" {
		return ""
	}
	lower := strings.ToLower(token)
	if strings.HasPrefix(lower, "authorization") {
		token = strings.TrimSpace(token[len("authorization"):])
		lower = strings.ToLower(token)
	}
	if strings.HasPrefix(lower, "bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	return token
}

func looksLikeJWT(token string) bool {
	parts := strings.Split(token, ".")
	return len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] != ""
}

func jwtExpUnix(token string) (int64, bool) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return 0, false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, false
	}
	var payload struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return 0, false
	}
	if payload.Exp <= 0 {
		return 0, false
	}
	return payload.Exp, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func randomString(length int) (string, error) {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~"
	var sb strings.Builder
	sb.Grow(length)
	max := big.NewInt(int64(len(chars)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(chars[n.Int64()])
	}
	return sb.String(), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
