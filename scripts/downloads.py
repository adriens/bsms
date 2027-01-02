"""Téléchargements des binaires de bsms par canal, d'après les compteurs
des fichiers de release GitHub (les seuls disponibles : ni visiteur ni pays).

    uv run --no-project python scripts/downloads.py            # tableau
    uv run --no-project python scripts/downloads.py --badges out/

--badges écrit un fichier JSON shields.io « endpoint » par canal ; le
workflow downloads les publie sur la branche badges pour le README.
Bibliothèque standard seulement ; GITHUB_TOKEN, s'il existe, lève la limite
de l'API anonyme.
"""

import argparse
import json
import os
import re
import urllib.request

REPO = "adriens/bsms"

# (canal, libellé du badge, logo simple-icons, couleur, motif du nom de fichier)
CHANNELS = [
    ("deb", ".deb", "debian", "A81D33", r"\.deb$"),
    ("rpm", ".rpm", "fedora", "51A2DA", r"\.rpm$"),
    ("arch", "Arch", "archlinux", "1793D1", r"\.pkg\.tar\.zst$"),
    ("aur", "AUR", "archlinux", "1793D1", r"^bsms_aur_.*\.tar\.gz$"),
    ("homebrew", "Homebrew", "homebrew", "FBB040", r"^bsms_brew_.*\.tar\.gz$"),
    ("nix", "Nix", "nixos", "5277C3", r"^bsms_nix_.*\.tar\.gz$"),
    ("archive", "archive .tar.gz", "github", "555555", r"^bsms_.*\.tar\.gz$"),
]


def channel(name):
    """Canal d'un fichier de release ; None pour les sommes, signatures et SBOM."""
    if name.endswith(".sbom.json"):
        return None
    for key, _, _, _, pattern in CHANNELS:
        if re.search(pattern, name):
            return key
    return None


def releases():
    url = f"https://api.github.com/repos/{REPO}/releases?per_page=100"
    headers = {"Accept": "application/vnd.github+json"}
    if token := os.environ.get("GITHUB_TOKEN"):
        headers["Authorization"] = f"Bearer {token}"
    while url:
        with urllib.request.urlopen(urllib.request.Request(url, headers=headers), timeout=30) as r:
            yield from json.load(r)
            links = r.headers.get("Link", "")
            m = re.search(r'<([^>]+)>;\s*rel="next"', links)
            url = m.group(1) if m else None


def totals(rels):
    counts = {key: 0 for key, *_ in CHANNELS}
    for rel in rels:
        for asset in rel.get("assets", []):
            if key := channel(asset["name"]):
                counts[key] += asset["download_count"]
    return counts


def main():
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--badges", metavar="DOSSIER", help="écrit un JSON shields.io par canal")
    args = p.parse_args()
    counts = totals(releases())
    for key, label, *_ in CHANNELS:
        print(f"{counts[key]:6d}  {label}")
    print(f"{sum(counts.values()):6d}  total (hors sommes, signatures et SBOM)")
    if args.badges:
        os.makedirs(args.badges, exist_ok=True)
        for key, label, logo, color, _ in CHANNELS:
            badge = {"schemaVersion": 1, "label": label, "message": f"{counts[key]} téléchargements",
                     "color": color, "namedLogo": logo, "logoColor": "white"}
            with open(os.path.join(args.badges, f"{key}.json"), "w", encoding="utf-8") as f:
                json.dump(badge, f, ensure_ascii=False)
                f.write("\n")


if __name__ == "__main__":
    main()
