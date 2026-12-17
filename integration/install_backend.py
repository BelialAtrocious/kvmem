"""Install the manager's small backend extension; keep originals for review/rollback."""
import argparse
import shutil
from pathlib import Path


def replace_once(path, old, new):
    text = path.read_text(encoding='utf-8')
    if new in text:
        return
    if text.count(old) != 1:
        raise RuntimeError(f'Unsupported backend version: {path} (anchor count {text.count(old)})')
    backup = path.with_suffix(path.suffix + '.before-manager')
    if not backup.exists():
        shutil.copy2(path, backup)
    path.write_text(text.replace(old, new), encoding='utf-8')


def install(root):
    console = root / 'scripts/local-console.py'
    wrapper = root / 'tools/polystrata/server.py'
    shutil.copy2(Path(__file__).with_name('manager_settings.py'), root / 'scripts/manager_settings.py')
    replace_once(console, "            if path == '/api/chat/context':",
                 "            if path == '/api/manager/sampling':\n"
                 "                from manager_settings import get_settings\n"
                 "                from urllib.parse import parse_qs\n"
                 "                query = parse_qs(urlsplit(self.path).query)\n"
                 "                self.reply(200, get_settings(self.control, {k: v[0] for k, v in query.items()}))\n"
                 "            elif path == '/api/chat/context':")
    sampling_route = ("            if self.path == '/api/manager/sampling':\n"
                      "                from manager_settings import save_settings\n"
                      "                self.reply(200, save_settings(self.control, data)); return\n")
    draft_route = ("            if self.path == '/api/manager/draft':\n"
                   "                from manager_settings import find_draft\n"
                   "                self.reply(200, find_draft(data)); return\n")
    anchor = "            if is_chat:\n"
    old = sampling_route + anchor if sampling_route in console.read_text(encoding='utf-8') else anchor
    replace_once(console, old, sampling_route + draft_route + anchor)
    replace_once(wrapper, '        path = Path(directory) / "strata-kvmem.json"',
                 "        # Keep shared sampling settings across worker restarts, per model.\n"
                 "        sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'scripts'))\n"
                 "        from manager_settings import profile_dir\n"
                 "        persistent = profile_dir(str(args.model))\n"
                 "        persistent.mkdir(parents=True, exist_ok=True)\n"
                 "        path = persistent / 'strata-kvmem.json'")
    print(f'Installed persistent manager settings in {root}')


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('root', type=Path)
    install(parser.parse_args().root.resolve())
