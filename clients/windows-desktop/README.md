# Agora Windows 桌面客户端（纯 Go + Edge WebView2，零 CGO）

采用 `github.com/jchv/go-webview2` 构建的轻量级原生 Windows 桌面客户端，复用 Windows 10/11 内置的 Microsoft Edge WebView2 运行时，**无需 Node.js、无需 Rust、无需 Electron（安装包仅数 MB）**。

## 构建可执行文件

```powershell
cd clients/windows-desktop
powershell -ExecutionPolicy Bypass -File .\build-windows.ps1
```

## 运行与切换服务器

```powershell
# 默认连接上次记住的服务器（首次默认 http://127.0.0.1:8080；不可达时自动展示图形化服务器配置页）
.\AgoraDesktop.exe

# 指定 Linux Docker 线上地址启动
.\AgoraDesktop.exe -url https://forum.example.com
```
