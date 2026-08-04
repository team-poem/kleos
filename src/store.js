import { mkdirSync, copyFileSync, readFileSync, writeFileSync, existsSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { homedir } from 'node:os';

export const CONFIG_PATH = join(homedir(), '.kleos', 'config.json');

export function loadConfig() {
  if (!existsSync(CONFIG_PATH)) return {};
  try {
    return JSON.parse(readFileSync(CONFIG_PATH, 'utf8'));
  } catch {
    return {};
  }
}

export function saveConfig(config) {
  mkdirSync(dirname(CONFIG_PATH), { recursive: true });
  writeFileSync(CONFIG_PATH, `${JSON.stringify(config, null, 2)}\n`);
}

// StoreBackend port (spec 6-3). MVP backend: file:// — a mounted shared
// folder or NAS, the simplest self-hosted store. S3-compatible object storage
// is the next implementation of this same port.
export function createStore(storeUrl) {
  if (!storeUrl) return null;
  if (storeUrl.startsWith('file://')) {
    const root = storeUrl.slice('file://'.length);
    return {
      kind: 'file',
      root,
      upload(relPath, sourcePath) {
        const target = join(root, relPath);
        mkdirSync(dirname(target), { recursive: true });
        copyFileSync(sourcePath, target);
      },
      uploadData(relPath, data) {
        const target = join(root, relPath);
        mkdirSync(dirname(target), { recursive: true });
        writeFileSync(target, data);
      },
    };
  }
  throw new Error(`unsupported store url "${storeUrl}" — only file:// is implemented`);
}
