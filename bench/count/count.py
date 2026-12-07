"""Counts the tokens of each file given, as Claude reads them: one `claude -p` run per file (Haiku, no
tools, no settings), minus the same run on an empty prompt. Prints CSV: file,tokens."""
import concurrent.futures, json, subprocess, sys

def total(prompt):
    out = subprocess.run(["claude", "-p", "--model", "haiku", "--output-format", "json", "--tools", "",
                          "--system-prompt", "Reply ok.", "--setting-sources", "", "--strict-mcp-config",
                          "--no-session-persistence"], input=prompt, capture_output=True, text=True, check=True).stdout
    u = json.loads(out)["usage"]
    return u["input_tokens"] + u["cache_creation_input_tokens"] + u["cache_read_input_tokens"]

base = total(".")
files = sys.argv[1:]
with concurrent.futures.ThreadPoolExecutor(8) as ex:
    for f, n in zip(files, ex.map(lambda f: total(open(f).read() or "."), files)):
        print(f"{f},{n - base}", flush=True)
