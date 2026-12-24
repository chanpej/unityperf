type Setting = 'mode' | 'appIP' | 'wirelessAddress' | 'connectPhoneIP';

export function readSetting(key: Setting): string | undefined {
  try { return localStorage.getItem(`upa.connection.${key}`) ?? undefined; }
  catch { return undefined; }
}

export function writeSetting(key: Setting, value: string) {
  try {
    if (value.trim()) localStorage.setItem(`upa.connection.${key}`, value);
    else localStorage.removeItem(`upa.connection.${key}`);
  } catch { /* Keep the current window usable when storage is unavailable. */ }
}

/** 启动时是否自动监听小游戏。沿用旧版「小程序 / App」模式的存储，升级后行为不变。 */
export const loadListening = () => readSetting('mode') !== 'app';
export const saveListening = (on: boolean) => writeSetting('mode', on ? 'mini' : 'app');
