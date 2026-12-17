"""Persistent PolyStrata sampling defaults, shared by the console and worker."""
import hashlib
import http.client
import json
import math
import os
import re
from pathlib import Path
from urllib.parse import urlsplit

RANGES = {
    'temperature': (0, 2, False), 'top_p': (0.000001, 1, False),
    'top_k': (0, 2147483647, True), 'seed': (1, 4294967295, True),
}


def profile_dir(model):
    identity = os.path.normcase(os.path.abspath(model))
    digest = hashlib.sha256(identity.encode('utf-8')).hexdigest()[:24]
    return Path(os.environ['LOCALAPPDATA']) / 'KVMem' / 'manager' / digest


def settings_path(model):
    return profile_dir(model) / 'strata-kvmem.shared-settings.json'


def validate(values):
    if not isinstance(values, dict) or values.keys() - RANGES.keys():
        raise ValueError('Unknown sampling parameters')
    for key, value in values.items():
        low, high, integer = RANGES[key]
        if (type(value) not in (int, float) or not math.isfinite(value)
                or not low <= value <= high or (integer and int(value) != value)):
            raise ValueError(f'Invalid {key}: expected {low}..{high}')
    return values


def selected(control, data):
    backend, model = data.get('backend'), data.get('model')
    if backend != 'polystrata':
        raise ValueError('Persistent sampling currently supports PolyStrata only')
    if not isinstance(model, str) or not model or len(model) > 8192:
        raise ValueError('Select a model before saving sampling settings')
    state = control.status()
    active = (state.get('active_config') or {}).get('parameters', {})
    running = (state.get('state') == 'ready' and active.get('Backend') == backend
               and os.path.normcase(os.path.abspath(active.get('Model', '')))
               == os.path.normcase(os.path.abspath(model)))
    return model, state if running else None


def read_saved(model):
    try:
        data = json.loads(settings_path(model).read_text(encoding='utf-8'))
    except FileNotFoundError:
        return {}
    if not isinstance(data, dict):
        raise ValueError('Saved backend settings must be an object')
    return data


def get_settings(control, data):
    with control.lock:
        model, state = selected(control, data)
        settings = control.chat.get_json(state, '/settings') if state else None
        saved = settings.get('defaults', {}) if settings else read_saved(model)
        return {'values': {k: v for k, v in saved.items() if k in RANGES},
                'effective': settings.get('effective', {}) if settings else {},
                'live': bool(state)}


def save_settings(control, data):
    values = validate(data.get('values'))
    with control.lock:
        model, state = selected(control, data)
        existing = control.chat.get_json(state, '/settings').get('defaults', {}) if state else read_saved(model)
        defaults = {k: v for k, v in existing.items() if k not in RANGES}
        defaults.update(values)
        if state:
            parsed = urlsplit(state['url'])
            conn = http.client.HTTPConnection(parsed.hostname, parsed.port, timeout=10)
            headers = {'Content-Type': 'application/json'}
            auth = control.monitor_authorization()
            if auth:
                headers['Authorization'] = auth
            try:
                conn.request('POST', '/settings', json.dumps({'defaults': defaults}), headers)
                response = conn.getresponse()
                result = json.loads(response.read(65536))
                if response.status != 200:
                    raise ValueError(f'Backend rejected sampling: {result}')
            finally:
                conn.close()
        # Also covers a worker launched before the persistent config fix was installed.
        path = settings_path(model)
        path.parent.mkdir(parents=True, exist_ok=True)
        temporary = path.with_suffix('.tmp')
        temporary.write_text(json.dumps(defaults, ensure_ascii=False, indent=2), encoding='utf-8')
        temporary.replace(path)
        return get_settings(control, data)


def model_family(name):
    """Compare target/draft names without quantization, shard or draft markers."""
    stem = Path(name).stem.casefold()
    stem = re.sub(r'(?i)(?:dspark|dflash2?|draft)[-_ ]*', '', stem)
    stem = re.split(r'(?i)[-_ ](?:gsq|rco|ud|iq\d|q\d|bf16|fp16|f16|fp32|f32|\d{5}-of-)', stem)[0]
    return re.sub(r'[^a-z0-9]', '', stem)


def find_draft(data):
    model = data.get('model')
    if not isinstance(model, str) or not model or len(model) > 8192:
        return {'path': '', 'mode': None, 'family': ''}
    target = Path(model.strip().strip('"'))
    if not target.is_absolute() or not target.is_file() or target.suffix.casefold() != '.gguf':
        return {'path': '', 'mode': None, 'family': ''}
    family = model_family(target.name)
    candidates = []
    for candidate in target.parent.iterdir():
        if (candidate.suffix.casefold() != '.gguf' or not candidate.is_file()
                or candidate == target or re.search(r'-0000[2-9]-of-', candidate.stem)):
            continue
        marker = re.search(r'(?i)dspark|dflash2?', candidate.stem)
        if marker and family and model_family(candidate.name) == family:
            candidates.append((candidate, 'mtp' if marker[0].casefold() == 'dspark' else 'dflash2'))
    # Keep a valid manual choice when several quantizations are present.
    existing = os.path.normcase(str(data.get('current', '')))
    candidates.sort(key=lambda item: (os.path.normcase(str(item[0])) != existing,
                                     item[1] != ('mtp' if family.startswith('inkling') else 'dflash2'),
                                     item[0].name.casefold()))
    result = {'path': '', 'mode': None, 'family': family, 'matches': len(candidates)}
    if candidates:
        result.update(path=str(candidates[0][0]), mode=candidates[0][1])
    return result
