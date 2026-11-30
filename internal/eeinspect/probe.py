# Copyright 2026 Klaus Wissmann
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# What `tangsible ee inspect` runs inside an image (design-docs/EEinspect.md):
# prints one JSON document describing the image's operating system, package
# manager, installed system packages, Python packages, ansible-core,
# collections and a few binaries. Standard library only; every step that can
# fail is isolated, so a thin image still yields what it has. The binaries to
# look for are the arguments. Nothing is installed or written.
import sys

# "python3 -c" puts the working directory (the user's project) first on the
# module path; nothing in it should shadow a module of the image.
sys.path[:] = [p for p in sys.path if p not in ("", ".")]

import json  # noqa: E402
import os  # noqa: E402
import shutil  # noqa: E402
import subprocess  # noqa: E402

doc = {"errors": []}


def run(argv, timeout=120):
    try:
        p = subprocess.run(argv, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                           universal_newlines=True, timeout=timeout)
    except Exception as e:  # missing binary, timeout
        return None, str(e)
    if p.returncode != 0:
        lines = (p.stderr or "").strip().splitlines()
        return None, lines[-1] if lines else "exit %d" % p.returncode
    return p.stdout, None


def fail(what, why):
    doc["errors"].append("%s: %s" % (what, why))


# Operating system.
osr = {}
for path in ("/etc/os-release", "/usr/lib/os-release"):
    try:
        with open(path) as f:
            for line in f:
                line = line.strip()
                if "=" in line and not line.startswith("#"):
                    k, v = line.split("=", 1)
                    osr[k] = v.strip().strip('"').strip("'")
        break
    except OSError:
        continue
doc["os"] = {k: osr.get(k, "") for k in ("PRETTY_NAME", "ID", "ID_LIKE", "VERSION_ID")}

# Package manager and the installed system packages.
managers = ["dnf", "microdnf", "yum", "apt-get", "apk", "zypper"]
doc["package_managers"] = [m for m in managers if shutil.which(m)]
packages, family = [], ""
if shutil.which("rpm"):
    family = "rpm"
    out, err = run(["rpm", "-qa", "--qf", "%{NAME}\t%{VERSION}-%{RELEASE}\t%{INSTALLTIME}\t%{ARCH}\n"])
    if err:
        fail("rpm -qa", err)
    for line in (out or "").splitlines():
        p = line.split("\t")
        if len(p) >= 3:
            try:
                when = int(p[2])
            except ValueError:
                when = 0
            packages.append({"name": p[0], "version": p[1], "installed": when})
elif shutil.which("dpkg-query"):
    family = "dpkg"
    out, err = run(["dpkg-query", "-W", "-f", "${Package}\t${Version}\t${db:Status-Abbrev}\n"])
    if err:
        fail("dpkg-query", err)
    for line in (out or "").splitlines():
        p = line.split("\t")
        if len(p) >= 2 and (len(p) < 3 or p[2].startswith("ii")):
            packages.append({"name": p[0], "version": p[1], "installed": 0})
elif shutil.which("apk"):
    family = "apk"
    out, err = run(["apk", "info", "-v"])
    if err:
        fail("apk info", err)
    for line in (out or "").splitlines():
        parts = line.rsplit("-", 2)
        if len(parts) == 3:
            packages.append({"name": parts[0], "version": parts[1] + "-" + parts[2], "installed": 0})
doc["package_family"] = family
doc["packages"] = packages

# Python, pip, ansible.
doc["python"] = {"path": sys.executable, "version": "%d.%d.%d" % sys.version_info[:3]}
out, err = run([sys.executable, "-m", "pip", "list", "--format", "json", "--disable-pip-version-check"])
if err:
    fail("pip list", err)
    doc["pip"] = []
else:
    try:
        doc["pip"] = [{"name": p["name"], "version": p["version"]} for p in json.loads(out)]
    except (ValueError, KeyError, TypeError) as e:
        fail("pip list", "unreadable output: %s" % e)
        doc["pip"] = []

core = runner = None
try:
    import ansible.release
    core = ansible.release.__version__
except Exception:
    pass
try:
    from importlib import metadata
    runner = metadata.version("ansible-runner")
except Exception:
    pass
doc["ansible"] = {"core": core, "runner": runner}

doc["collections"] = []
if shutil.which("ansible-galaxy"):
    out, err = run(["ansible-galaxy", "collection", "list", "--format", "json"])
    if err:
        fail("ansible-galaxy collection list", err)
    else:
        try:
            seen = {}
            for path, colls in json.loads(out).items():
                for name, info in colls.items():
                    seen.setdefault(name, {"name": name, "version": info.get("version", ""), "path": path})
            doc["collections"] = sorted(seen.values(), key=lambda c: c["name"])
        except (ValueError, AttributeError, TypeError) as e:
            fail("ansible-galaxy collection list", "unreadable output: %s" % e)

# Binaries asked about, config baked in, and what a run would find.
doc["binaries"] = {b: shutil.which(b) or "" for b in sys.argv[1:]}
doc["env"] = {k: v for k, v in os.environ.items() if k.startswith("ANSIBLE_")}
doc["ansible_cfg"] = [p for p in ("/etc/ansible/ansible.cfg",) if os.path.exists(p)]
home = os.environ.get("HOME", "")
doc["identity"] = {"uid": os.getuid(), "home": home, "home_writable": bool(home) and os.access(home, os.W_OK)}

json.dump(doc, sys.stdout)
