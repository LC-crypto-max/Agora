//go:build windows

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jchv/go-webview2"
)

type desktopConfig struct {
	ServerURL string `json:"server_url"`
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "AgoraDesktop", "config.json")
}

func loadConfig() desktopConfig {
	data, err := os.ReadFile(configPath())
	if err != nil {
		return desktopConfig{ServerURL: "http://127.0.0.1:8080"}
	}
	var cfg desktopConfig
	if err := json.Unmarshal(data, &cfg); err != nil || strings.TrimSpace(cfg.ServerURL) == "" {
		return desktopConfig{ServerURL: "http://127.0.0.1:8080"}
	}
	return cfg
}

func saveConfig(cfg desktopConfig) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o600)
}

func normalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("服务器地址不能为空")
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("无效的服务器地址")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isServerReachable(baseURL string) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(baseURL + "/healthz")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 500
}

func launcherHTML(currentURL string, errMsg string) string {
	safeURL := strings.ReplaceAll(currentURL, `"`, `&quot;`)
	errBlock := ""
	if errMsg != "" {
		errBlock = `<div class="err">` + errMsg + `</div>`
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<title>Agora Desktop</title>
<style>
  * { box-sizing: border-box; }
  body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #0b1120; color: #e2e8f0; font-family: "Segoe UI", "Microsoft YaHei", sans-serif; }
  .card { width: min(460px, 92vw); background: #111a2e; border: 1px solid #253352; border-radius: 16px; padding: 28px; box-shadow: 0 20px 50px rgba(0,0,0,0.45); }
  h1 { margin: 0 0 8px; font-size: 1.45rem; }
  p { margin: 0 0 18px; color: #94a3b8; font-size: 0.92rem; line-height: 1.6; }
  label { display: block; font-size: 0.85rem; color: #cbd5e1; margin-bottom: 6px; font-weight: 600; }
  input { width: 100%%; padding: 11px 13px; border-radius: 10px; border: 1px solid #253352; background: #1b2740; color: #fff; font-size: 0.95rem; margin-bottom: 14px; }
  button { width: 100%%; padding: 11px 16px; border: none; border-radius: 10px; background: #3457d5; color: #fff; font-size: 0.95rem; font-weight: 700; cursor: pointer; }
  button:hover { background: #4668e6; }
  .err { margin-bottom: 14px; padding: 10px 12px; border-radius: 9px; background: rgba(248,113,113,0.16); color: #fca5a5; border: 1px solid rgba(248,113,113,0.35); font-size: 0.86rem; }
  .hint { margin-top: 14px; font-size: 0.8rem; color: #64748b; }
</style>
</head>
<body>
  <div class="card">
    <h1>Agora Windows 桌面客户端</h1>
    <p>连接到部署在 Linux Docker 或本地的 Agora 社区服务，畅享贴吧楼中楼、知识图谱、正反辩论台与实时推送。</p>
    %s
    <form id="cfg-form">
      <label for="url">Agora 服务器地址</label>
      <input id="url" type="url" value="%s" required placeholder="https://forum.example.com 或 http://127.0.0.1:8080">
      <button type="submit">连接并记住服务器</button>
    </form>
    <div class="hint">快捷键提示：进入社区后按 Ctrl+K 呼出命令面板，按 t 切换深色/浅色主题。</div>
  </div>
  <script>
    document.getElementById('cfg-form').addEventListener('submit', async e => {
      e.preventDefault();
      const val = document.getElementById('url').value.trim();
      if (window.agoraConnect) {
        const res = await window.agoraConnect(val);
        if (res && res.error) alert(res.error);
      }
    });
  </script>
</body>
</html>`, errBlock, safeURL)
}

func main() {
	urlFlag := flag.String("url", "", "覆盖启动连接的 Agora 服务器地址（例如 https://forum.example.com）")
	debugFlag := flag.Bool("debug", false, "启用 WebView2 开发者工具 (F12)")
	flag.Parse()

	cfg := loadConfig()
	if strings.TrimSpace(*urlFlag) != "" {
		if norm, err := normalizeURL(*urlFlag); err == nil {
			cfg.ServerURL = norm
			_ = saveConfig(cfg)
		}
	}

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     *debugFlag,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "Agora — 知识社区与专栏博客",
			Width:  1280,
			Height: 820,
			Center: true,
		},
	})
	if w == nil {
		fmt.Fprintln(os.Stderr, "初始化 Microsoft Edge WebView2 失败，请确认 Windows 已安装 WebView2 Runtime。")
		os.Exit(1)
	}
	defer w.Destroy()

	// Bind native Go bridge so the launcher or web UI can switch server URL cleanly.
	_ = w.Bind("agoraConnect", func(raw string) map[string]string {
		norm, err := normalizeURL(raw)
		if err != nil {
			return map[string]string{"error": err.Error()}
		}
		_ = saveConfig(desktopConfig{ServerURL: norm})
		w.Dispatch(func() {
			w.Navigate(norm)
		})
		return map[string]string{"ok": "1", "url": norm}
	})

	_ = w.Bind("agoraOpenLauncher", func() {
		latest := loadConfig()
		w.Dispatch(func() {
			w.SetHtml(launcherHTML(latest.ServerURL, ""))
		})
	})

	if isServerReachable(cfg.ServerURL) {
		w.Navigate(cfg.ServerURL)
	} else {
		w.SetHtml(launcherHTML(cfg.ServerURL, "暂未连接到 "+cfg.ServerURL+"，请确认服务器已启动或填写新的 Linux Docker 部署地址。"))
	}
	w.Run()
}
