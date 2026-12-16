import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    // 浅色主题对比度测试以 ?raw 读取这两份样式表，其余 CSS 仍按默认替换为空模块。
    css: { include: [/[\\/]public[\\/]style\.css/, /[\\/]src[\\/]desktop\.css/] },
  },
});
