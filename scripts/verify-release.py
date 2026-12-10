"""Check one complete macOS-built WakeHinge release before uploading it."""

import hashlib
import io
from pathlib import Path
import plistlib
import re
import struct
import subprocess
import sys
import tarfile
import tempfile
import zipfile

NOTICES = "THIRD-PARTY-NOTICES.txt"


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def check_manifest(dist, packages):
    seen = set()
    for line in (dist / "SHA256SUMS").read_text(encoding="ascii").splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  ([A-Za-z0-9_.-]+)", line)
        require(match, "Malformed SHA256SUMS entry")
        digest, name = match.groups()
        require(name in packages and name not in seen, f"Unexpected asset: {name}")
        require(hashlib.sha256((dist / name).read_bytes()).hexdigest() == digest, f"Checksum mismatch: {name}")
        seen.add(name)
    require(seen == packages, f"Missing packages: {sorted(packages - seen)}")


def verify_notices(contents, package):
    supplement = Path(__file__).with_name("third-party-notices.txt").read_bytes()
    require(b"Copyright 2009 The Go Authors." in contents and
            b"Redistributions in binary form must reproduce" in contents and
            contents.endswith(supplement), f"Missing third-party notices: {package}")


def prompts():
    directory = Path(__file__).resolve().parents[1] / "internal/aiprompt"
    for language, readme in (("en", "README.md"), ("tr", "README.tr.md")):
        name = f"ai-prompt-{language}.txt"
        content = (directory / name).read_bytes()
        require(content.decode("utf-8") in (directory.parents[1] / readme).read_text(encoding="utf-8"),
                f"Prompt differs from the published guide: {name}")
        yield name, content


def verify_macos(path, version, arch):
    with tempfile.TemporaryDirectory() as temp:
        subprocess.run(["unzip", "-q", str(path), "-d", temp], check=True)
        bundle = Path(temp) / "WakeHinge.app"
        contents = bundle / "Contents"
        verify_notices((contents / "Resources" / NOTICES).read_bytes(), path.name)
        for name, content in prompts():
            require((contents / "Resources" / name).read_bytes() == content, f"Invalid prompt: {name}")
        info = plistlib.loads((contents / "Info.plist").read_bytes())
        require(info["CFBundleShortVersionString"] == version, f"Wrong bundle version: {path.name}")
        icon = contents / "Resources" / info["CFBundleIconFile"]
        require(icon.read_bytes()[:4] == b"icns", f"Missing bundle icon: {path.name}")
        require(info["CFBundleExecutable"] == "launch-wakehinge", f"Wrong bundle launcher: {path.name}")
        for binary in ("launch-wakehinge", "wakehinge"):
            architecture = "x86_64" if arch == "amd64" else "arm64"
            subprocess.run(["lipo", str(contents / "MacOS" / binary), "-verify_arch", architecture], check=True)
        subprocess.run(["codesign", "--verify", "--strict", "--deep", str(bundle)], check=True)


def verify_windows(path, arch):
    with zipfile.ZipFile(path) as archive:
        verify_notices(archive.read(NOTICES), path.name)
        exe = archive.read("WakeHinge.exe")
    for name, content in prompts():
        require(content in exe, f"Missing embedded {name} in {path.name}")
    pe = struct.unpack_from("<I", exe, 0x3C)[0]
    require(exe[pe:pe + 4] == b"PE\0\0", f"Invalid executable: {path.name}")
    machine, sections = struct.unpack_from("<HH", exe, pe + 4)
    require(machine == {"amd64": 0x8664, "arm64": 0xAA64}[arch], f"Wrong architecture: {path.name}")
    optional_size = struct.unpack_from("<H", exe, pe + 20)[0]
    section_start = pe + 24 + optional_size
    section_names = [exe[offset:offset + 8].rstrip(b"\0") for offset in range(section_start, section_start + 40 * sections, 40)]
    require(b".rsrc" in section_names, f"Missing Windows resources: {path.name}")


def verify_linux(dist, version, arch):
    tarball = dist / f"wakehinge-{version}-linux-{arch}.tar.gz"
    with tarfile.open(tarball) as archive:
        verify_notices(archive.extractfile(NOTICES).read(), tarball.name)
        for program in ("wakehinge", "wakehinge-gtk"):
            require(archive.getmember(program).mode & 0o111, f"Missing executable permission: {program}")
        require(archive.getmember("wakehinge.png").size > 0, f"Missing Linux icon: {tarball.name}")
        for name, content in prompts():
            require(archive.extractfile(name).read() == content, f"Invalid {name} in {tarball.name}")
        header = archive.extractfile("wakehinge").read(20)
        require(header[:4] == b"\x7fELF" and struct.unpack_from("<H", header, 18)[0] == {"amd64": 62, "arm64": 183}[arch],
                f"Wrong Linux executable: {tarball.name}")
    deb = dist / f"wakehinge_{version}_{arch}.deb"
    control = subprocess.check_output(["ar", "-p", str(deb), "control.tar.gz"])
    with tarfile.open(fileobj=io.BytesIO(control), mode="r:gz") as archive:
        fields = archive.extractfile("./control").read().decode().splitlines()
        for field in ("Package: wakehinge", f"Version: {version}", f"Architecture: {arch}"):
            require(field in fields, f"Invalid {field} in {deb.name}")
    payload = subprocess.check_output(["ar", "-p", str(deb), "data.tar.gz"])
    with tarfile.open(fileobj=io.BytesIO(payload), mode="r:gz") as archive:
        verify_notices(archive.extractfile("./usr/share/doc/wakehinge/" + NOTICES).read(), deb.name)
        for name, content in prompts():
            require(archive.extractfile("./usr/share/wakehinge/" + name).read() == content, f"Invalid {name} in {deb.name}")
        for name in ("./usr/bin/wakehinge", "./usr/bin/wakehinge-gtk", "./usr/share/applications/com.zaimcompany.wakehinge.desktop",
                     "./usr/share/icons/hicolor/256x256/apps/com.zaimcompany.wakehinge.png"):
            require(archive.getmember(name).size > 0, f"Missing {name} in {deb.name}")


if __name__ == "__main__":
    version, directory = sys.argv[1:]
    require(re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version), "Expected MAJOR.MINOR.PATCH")
    dist = Path(directory).resolve()
    packages = set()
    for arch in ("amd64", "arm64"):
        packages.update((f"wakehinge-{version}-macos-{arch}.zip", f"wakehinge-{version}-windows-{arch}.zip",
                         f"wakehinge-{version}-linux-{arch}.tar.gz", f"wakehinge_{version}_{arch}.deb"))
    check_manifest(dist, packages)
    for arch in ("amd64", "arm64"):
        verify_macos(dist / f"wakehinge-{version}-macos-{arch}.zip", version, arch)
        verify_windows(dist / f"wakehinge-{version}-windows-{arch}.zip", arch)
        verify_linux(dist, version, arch)
    print(f"Verified {len(packages)} packages and SHA256SUMS for WakeHinge {version}.")
