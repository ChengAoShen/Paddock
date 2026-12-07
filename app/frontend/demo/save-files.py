# save-files.py <recorded output> <lang>: writes the files record-files.js
# answered into demo/_files-<lang>/, named as runtime.js asks for them.
import base64, json, os, re, sys
src, lang = sys.argv[1], sys.argv[2]
here = os.path.dirname(os.path.abspath(__file__))
files = json.loads(open(src).read().split("||", 1)[1])
ws = json.load(open(os.path.join(here, f"data-{lang}.json")))["Paddock.Workspace []"]
paths = {"dlv:" + d["id"]: d["path"] for d in ws["deliverables"]}
out = os.path.join(here, f"_files-{lang}")
os.makedirs(out, exist_ok=True)
for ref, b64 in files.items():
    ext = (re.search(r"\.\w+$", paths.get(ref, "")) or [""])[0] if ref.startswith("dlv:") else ".png" if ref.startswith("att:") else ""
    name = re.sub(r"[^\w.-]", "-", ref) + ext
    open(os.path.join(out, name), "wb").write(base64.b64decode(b64))
    print(name)
