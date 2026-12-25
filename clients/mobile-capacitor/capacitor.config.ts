import type { CapacitorConfig } from '@capacitor/cli';

// 将 AGORA_SERVER_URL 替换为你部署在 Linux Docker 上的 Agora 地址（如 https://forum.example.com）
const serverURL = process.env.AGORA_SERVER_URL || '';

const config: CapacitorConfig = {
  appId: 'com.agora.community',
  appName: 'Agora',
  webDir: 'www',
  server: serverURL
    ? {
        url: serverURL,
        cleartext: serverURL.startsWith('http://'),
      }
    : undefined,
  plugins: {
    StatusBar: {
      style: 'DARK',
      backgroundColor: '#3457d5',
    },
  },
};

export default config;
