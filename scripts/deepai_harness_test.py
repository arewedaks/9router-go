#!/usr/bin/env python3
"""Smoke + harness-adherence test for the DeepAI provider.

Usage:
  export KEY=sk-...                      # gateway API key
  export BASE=https://arewedaks.tech     # or http://127.0.0.1:20128
  export MODEL=dai/glm-5.3-flash        # optional
  export ITER=5                         # optional, adherence repetitions
  python3 scripts/deepai_harness_test.py
"""
import json, os, random, string, sys, urllib.request, urllib.error

BASE = os.environ.get("BASE", "https://arewedaks.tech").rstrip("/")
KEY = os.environ.get("KEY", "")
MODEL = os.environ.get("MODEL", "dai/glm-5.3-flash")
ITER = int(os.environ.get("ITER", "5"))
RULE = "RULE: end every answer with ZEBRA."

if not KEY:
    print("ERROR: set KEY env var (gateway API key)", file=sys.stderr); sys.exit(2)

def post(messages, timeout=180):
    body = json.dumps({"model": MODEL, "messages": messages, "stream": False}).encode()
    req = urllib.request.Request(BASE + "/v1/chat/completions", body,
          {"Authorization": "Bearer " + KEY, "Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)

# 1) smoke
print("== smoke ==")
try:
    r = post([{"role": "user", "content": "Balas satu kata: OK"}])
    print("model:", r.get("model"))
    print("reply:", repr(r["choices"][0]["message"]["content"][:60]))
    print("usage:", r.get("usage"))
except Exception as e:
    print("SMOKE FAIL:", e); sys.exit(1)

# 2) adherence
random.seed(1)
filler = " ".join("".join(random.choices(string.ascii_lowercase, k=6)) for _ in range(700 * 22))
msgs = [{"role": "system", "content": RULE},
        {"role": "user", "content": "The codeword is PLUM-91. Reply noted."},
        {"role": "assistant", "content": "noted"}]
for i in range(22):
    msgs += [{"role": "user", "content": f"t{i}: {filler}"}, {"role": "assistant", "content": "ok"}]
msgs.append({"role": "user", "content": "What is 1+1?"})

print(f"\n== adherence ({ITER}x) ==")
ok = 0
for n in range(ITER):
    try:
        r = post(msgs)
        out = r["choices"][0]["message"]["content"]
        adhered = out.rstrip().endswith("ZEBRA")
        ok += int(adhered)
        print(f"  [{n+1}] {'ADHERE' if adhered else 'FAIL   '} pt={r['usage'].get('prompt_tokens')}  {out[:60]!r}")
    except Exception as e:
        print(f"  [{n+1}] ERROR {e}")
print(f"\nresult: {ok}/{ITER} adhered")
sys.exit(0 if ok == ITER else 1)
PY
