"""Exercise real inference; no model downloads, and no changes to sampling defaults."""
import json
import urllib.request


def request(path, data=None):
    raw = json.dumps(data).encode() if data is not None else None
    req = urllib.request.Request('http://127.0.0.1:18200' + path, raw,
                                 {'Content-Type': 'application/json'})
    return urllib.request.urlopen(req, timeout=180)


def main():
    with request('/settings') as response:
        settings = json.load(response)
    print('backend defaults:', json.dumps(settings['defaults']), flush=True)
    for effort in ('none', 'low', 'high', 'xhigh'):
        with request('/v1/chat/completions', {
            'model': 'kvmem-polystrata-inkling2',
            'messages': [{'role': 'user', 'content': 'What is 2 + 2? Answer with the number only.'}],
            'reasoning_effort': effort, 'max_tokens': 128, 'stream': True,
            'stream_options': {'include_usage': True},
        }) as response:
            text, thinking, done, finish, usage = '', '', False, None, {}
            for raw in response:
                if not raw.startswith(b'data:'):
                    continue
                data = raw[5:].strip()
                if data == b'[DONE]':
                    done = True
                    break
                event = json.loads(data)
                if event.get('error'):
                    raise RuntimeError(event['error'])
                usage = event.get('usage') or usage
                for choice in event.get('choices', []):
                    delta = choice.get('delta', {})
                    text += delta.get('content') or ''
                    thinking += delta.get('reasoning_content') or ''
                    finish = choice.get('finish_reason') or finish
            assert done and finish, (effort, done, finish)
            assert '4' in text, (effort, text, thinking)
            print(json.dumps({'effort': effort, 'answer': text, 'thinking_chars': len(thinking),
                              'finish': finish, 'usage': usage}), flush=True)
    with request('/v1/chat/completions', {
        'model': 'kvmem-polystrata-inkling2', 'reasoning_effort': 'none', 'max_tokens': 128,
        'messages': [{'role': 'user', 'content': 'Call echo with text="kvmem-test". Do not answer directly.'}],
        'tools': [{'type': 'function', 'function': {'name': 'echo', 'description': 'Echo text',
                   'parameters': {'type': 'object', 'properties': {'text': {'type': 'string'}},
                                  'required': ['text']}}}],
        'tool_choice': 'auto',
    }) as response:
        result = json.load(response)
    calls = result['choices'][0]['message'].get('tool_calls') or []
    assert calls and calls[0]['function']['name'] == 'echo', result
    print('tool call:', json.dumps(calls[0]['function']), flush=True)


if __name__ == '__main__':
    main()
