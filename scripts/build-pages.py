"""Build the public GitHub Pages directory from the two translations and shared assets."""

import argparse
from html import escape
import json
from pathlib import Path
from shutil import copyfile
from string import Template

ROOT = Path(__file__).resolve().parents[1]
SITE = ROOT / "site"
URL = "https://zaimcompany.github.io/wakehinge/"
ASSETS = (
    SITE / "style.css",
    SITE / "releases.js",
    SITE / "laptop.webp",
    SITE / "icon.webp",
    ROOT / "assets/brand/social-preview.png",
    ROOT / "docs/images/macos-panel.png",
    ROOT / "docs/images/macos-panel-en.png",
)


def build(output):
    template = Template((SITE / "index.html").read_text(encoding="utf-8"))
    for lang, base, alternate, other_lang, other_name, readme in (
        ("en", "./", "tr/index.html", "tr", "Türkçe", "README.md"),
        ("tr", "../", "../index.html", "en", "English", "README.tr.md"),
    ):
        path = "" if lang == "en" else "tr/"
        strings = json.loads((SITE / f"{lang}.json").read_text(encoding="utf-8"))
        html = template.substitute(
            {key: escape(value) for key, value in strings.items()},
            lang=lang, base=base, home="index.html", alternate=alternate,
            other_lang=other_lang, other_name=other_name, readme=readme, canonical=URL + path,
        )
        directory = output / path
        directory.mkdir(parents=True, exist_ok=True)
        (directory / "index.html").write_text(html, encoding="utf-8")

    assets = output / "assets"
    assets.mkdir(exist_ok=True)
    for source in ASSETS:
        copyfile(source, assets / source.name)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="output directory, e.g. dist/pages")
    build(parser.parse_args().output)
