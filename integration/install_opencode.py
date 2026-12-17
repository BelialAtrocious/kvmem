"""Add the tested local API and its backend-authority plugin to OpenCode V2."""
from datetime import datetime
import json
from pathlib import Path
import shutil


def install():
    config_dir = Path.home() / '.config/opencode'
    config = config_dir / 'opencode.json'
    data = json.loads(config.read_text(encoding='utf-8-sig'))
    backup = config.with_name('opencode.before-kvmem-' + datetime.now().strftime('%Y%m%d-%H%M%S') + '.json')
    shutil.copy2(config, backup)
    data.setdefault('providers', {})['kvmem'] = {
        'name': 'KVMem 本机后端',
        'package': '@opencode/ai/providers/openai-compatible',
        'settings': {'baseURL': 'http://127.0.0.1:18200/v1', 'encoding': 'none'},
        'models': {'local': {}},
    }
    destination = config_dir / 'plugins/kvmem-backend'
    destination.mkdir(parents=True, exist_ok=True)
    shutil.copy2(Path(__file__).with_name('opencode') / 'index.ts', destination / 'index.ts')
    temporary = config.with_suffix('.kvmem.tmp')
    temporary.write_text(json.dumps(data, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    temporary.replace(config)
    print('Added kvmem/local; existing default model and providers preserved.')


if __name__ == '__main__':
    install()
