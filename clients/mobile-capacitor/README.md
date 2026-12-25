# Agora 移动端打包指南（PWA + Capacitor Android/iOS）

Agora 服务端已原生内置：
- **PWA 零打包安装**：手机浏览器（iOS Safari / Android Chrome）访问你的 Agora 地址即可点击「添加到主屏幕」，自动启用 `/manifest.webmanifest`、`/sw.js` 离线资源缓存与底部原生风格 Tab 栏。
- **移动端 Bearer Token API**：提供 `POST /api/v1/auth/login`、`GET /api/v1/auth/me`、`GET /api/v1/posts`、`GET /api/v1/posts/{id}`、`GET /api/v1/graph`，可配合任意原生壳（Capacitor / Flutter / React Native）接入。

## 使用 Capacitor 打包 Android APK / iOS IPA

```bash
cd clients/mobile-capacitor
npm install

# 方式 A：直连你部署在 Linux Docker 的线上域名
export AGORA_SERVER_URL="https://forum.example.com"
npx cap add android
npx cap sync
npx cap open android

# 方式 B：不设置 AGORA_SERVER_URL，使用内置服务器地址配置页（www/index.html）打包，安装后可自由切换多个 Agora 社区实例
```
