#!/usr/bin/env python3
"""Generate ../catalog.json and geosite-tags.txt for internal/geo.

Sources:
  /usr/share/iso-codes/json/iso_3166-1.json      (alpha_2, English name)
  country-codes.csv (datasets/country-codes)     (ccTLD, Russian short name)
  GitHub tree API, branch rule-set               (available geosite tags)

Run once from this directory: python3 gen_catalog.py
"""
import csv
import io
import json
import os
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
GEO_SITE = "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/{tag}.srs"
GEO_IP = "https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/{tag}.srs"
TAGS_FILE = os.path.join(HERE, "geosite-tags.txt")
ISO_FILE = "/usr/share/iso-codes/json/iso_3166-1.json"
CSV_URL = ("https://raw.githubusercontent.com/datasets/country-codes/"
           "master/data/country-codes.csv")


def fetch(url):
    req = urllib.request.Request(url, headers={"User-Agent": "forklient-catalog"})
    with urllib.request.urlopen(req, timeout=60) as r:
        return r.read()


def geosite_tags():
    if os.path.exists(TAGS_FILE):
        with open(TAGS_FILE, encoding="utf-8") as f:
            names = [l.strip() for l in f if l.strip()]
        return [n[:-len(".srs")] for n in names]
    url = ("https://api.github.com/repos/SagerNet/sing-geosite/"
           "git/trees/rule-set?recursive=1")
    tree = json.loads(fetch(url))["tree"]
    names = sorted(t["path"] for t in tree if t["path"].startswith("geosite-")
                   and t["path"].endswith(".srs"))
    with open(TAGS_FILE, "w", encoding="utf-8") as f:
        f.write("\n".join(names) + "\n")
    return [n[:-len(".srs")] for n in names]


def main():
    tags = set(geosite_tags())
    print("geosite tags:", len(tags))

    with open(ISO_FILE, encoding="utf-8") as f:
        iso = {x["alpha_2"]: x["name"] for x in json.load(f)["3166-1"]}
    rows = list(csv.DictReader(io.StringIO(
        fetch(CSV_URL).decode("utf-8"), newline="")))

    countries = []
    for r in rows:
        code = r["ISO3166-1-Alpha-2"].strip()
        if not code or code not in iso:
            continue
        tld = r["TLD"].strip().split(";")[0].lstrip(".").strip().lower()
        title = r["UNTERM Russian Short"].strip() or iso[code]
        title = title.rstrip(".").strip()
        dom_tag = "geosite-category-" + code.lower()
        if dom_tag in tags:
            domains = {
                "id": dom_tag, "code": code.lower(), "kind": "domains",
                "source": "geosite", "title": "Домены: " + title,
                "url": GEO_SITE.format(tag=dom_tag),
            }
        else:
            domains = {
                "id": "tld-" + code.lower(), "code": code.lower(),
                "kind": "domains", "source": "tld",
                "title": "Домены: " + title + " (TLD)",
                "tld": tld, "approx": True,
            }
        countries.append({
            "code": code.lower(),
            "title": title,
            "title_en": iso[code],
            "tld": tld,
            "domains": domains,
            "ips": {
                "id": "geoip-" + code.lower(), "code": code.lower(),
                "kind": "ips", "source": "geoip",
                "title": "IP: " + title,
                "url": GEO_IP.format(tag="geoip-" + code.lower()),
            },
        })
    countries.sort(key=lambda c: c["code"])

    def cat(tag, title, group, kind="domains", code=None):
        if tag not in tags:
            print("skip missing tag:", tag)
            return None
        return {
            "id": tag, "code": code or tag.split("-", 1)[-1],
            "kind": kind, "source": "geosite", "title": title,
            "url": GEO_SITE.format(tag=tag), "group": group,
        }

    raw = [
        cat("geosite-category-ads-all", "Реклама", "block"),
        cat("geosite-category-games", "Игры", "services"),
        cat("geosite-telegram", "Telegram", "services"),
        dict(cat("geosite-telegram", "Telegram", "services"),
             id="geoip-telegram", kind="ips", source="geoip", code="telegram",
             url=GEO_IP.format(tag="geoip-telegram")),
        cat("geosite-youtube", "YouTube", "services"),
        cat("geosite-openai", "OpenAI", "services"),
        cat("geosite-anthropic", "Anthropic", "services"),
        cat("geosite-google-gemini", "Google Gemini", "services"),
        cat("geosite-discord", "Discord", "services"),
        cat("geosite-netflix", "Netflix", "services"),
        cat("geosite-tiktok", "TikTok", "services"),
        cat("geosite-steam", "Steam", "services"),
        cat("geosite-whatsapp", "WhatsApp", "services"),
        cat("geosite-category-public-tracker", "Торрент-трекеры", "block"),
        cat("geosite-category-ai-chat-!cn", "ИИ-чаты", "services"),
    ]
    categories = [c for c in raw if c]

    for code in ("ru", "us", "de", "cn", "ir"):
        try:
            req = urllib.request.Request(GEO_IP.format(tag="geoip-" + code),
                                         method="HEAD")
            with urllib.request.urlopen(req, timeout=30) as r:
                print("HEAD geoip-%s: %s" % (code, r.status))
        except Exception as e:  # noqa: BLE001
            print("HEAD geoip-%s failed: %s" % (code, e))

    out = {"countries": countries, "categories": categories}
    with open(os.path.join(HERE, "..", "catalog.json"), "w",
              encoding="utf-8") as f:
        json.dump(out, f, ensure_ascii=False, indent=1, sort_keys=False)
        f.write("\n")
    print("countries:", len(countries), "categories:", len(categories))


if __name__ == "__main__":
    main()
