#!/usr/bin/env python3
"""Probe an opencode free-lane model through a 9router gateway, one row per request.

Spoofs only what a caller still controls: client User-Agent and session header.
Egress is server-side pool config. Usage is read from the SSE stream because a
non-streaming reply collapses without a usage block.

    ./scripts/oc_probe.py -k sk-... --ua 'pi/1.7.0 (linux; node/v26.5.0; x64)'
    ./scripts/oc_probe.py -k sk-... --tokens 45000 -n 4 --session fixed-1
"""
import argparse
import json
import sys
import time
import urllib.error
import urllib.request
import uuid

def body(model, tokens, i):
    filler = ("alpha beta gamma delta epsilon zeta eta theta. " * (tokens // 8 + 1))[: tokens * 4]
    nonce = uuid.uuid4().hex[:8]  # keeps the request out of the gateway prompt cache
    return json.dumps({
        "model": model,
        "stream": True,
        "stream_options": {"include_usage": True},
        "messages": [{"role": "user", "content": f"{filler}\n\nRun {i} {nonce}: reply with the single word OK."}],
    }).encode()

def post(base, key, ua, session, payload, timeout):
    req = urllib.request.Request(
        base.rstrip("/") + "/v1/chat/completions", data=payload, method="POST",
        headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json", "User-Agent": ua},
    )
    if session:
        req.add_header("x-session-id", session)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return resp.status, resp.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace")
    except Exception as e:  # transport failure is a row too, not a crash
        return 0, str(e)

def usage(raw):
    """Last usage block seen in the SSE stream, plus the gate error if any."""
    prompt = cached = compl = 0
    note = "-"
    for line in raw.splitlines():
        line = line.strip()
        if line.startswith("data:"):
            line = line[5:].strip()
        if not line.startswith("{"):
            continue
        try:
            obj = json.loads(line)
        except ValueError:
            continue
        if isinstance(obj.get("usage"), dict):
            u = obj["usage"]
            prompt = u.get("prompt_tokens", prompt)
            compl = u.get("completion_tokens", compl)
            cached = (u.get("prompt_tokens_details") or {}).get("cached_tokens", cached)
        err = obj.get("error")
        if isinstance(err, dict):
            note = str(err.get("type") or err.get("message") or "-")[:60].replace(" ", "_")
    return prompt, compl, cached, note

def main():
    p = argparse.ArgumentParser()
    p.add_argument("-k", "--key", default="")
    p.add_argument("-b", "--base", default="http://127.0.0.1:20128")
    p.add_argument("-m", "--model", default="oc/deepseek-v4.1-flash-free")
    p.add_argument("--ua", default="OpenAI/Python 2.24.0")
    p.add_argument("--tokens", type=int, default=2000)
    p.add_argument("-n", type=int, default=3)
    p.add_argument("--sleep", type=float, default=2.0)
    p.add_argument("--timeout", type=float, default=300.0)
    p.add_argument("--session", default="")
    a = p.parse_args()
    if not a.key:
        sys.exit("need -k <api key>")

    print(f"{'req':<4}{'status':<7}{'prompt':<8}{'cached':<8}{'compl':<7}note")
    for i in range(1, a.n + 1):
        status, raw = post(a.base, a.key, a.ua, a.session, body(a.model, a.tokens, i), a.timeout)
        prompt, compl, cached, note = usage(raw)
        print(f"{i:<4}{status:<7}{prompt:<8}{cached:<8}{compl:<7}{note}")
        time.sleep(a.sleep)

if __name__ == "__main__":
    main()
