#!/usr/bin/env python3
"""Pure-metadata structural fingerprints and script URL extraction for Surge modules.

NEVER stores raw module text: each significant line inside a [Section] is reduced to
a truncated SHA-256 digest so subsequent runs can compute exact added/removed counts
(e.g., Rule +0 -11, Script +1 -0) without mirroring third-party module contents.
"""
from __future__ import annotations

import hashlib
import re

SECTION_RE = re.compile(r'^\[([^\]]+)\]\s*$')
SCRIPT_PATH_RE = re.compile(r'script-path\s*=\s*(https://[^\s,;"\']+)', re.IGNORECASE)

SECTION_ORDER = (
    'General', 'Rule', 'URL Rewrite', 'Map Local', 'Host',
    'Header Rewrite', 'Body Rewrite', 'Script', 'MITM', 'Panel',
)


def _line_hash(line: str) -> str:
    return hashlib.sha256(line.encode('utf-8')).hexdigest()[:12]


def parse_section_hashes(text: str) -> dict[str, list[str]]:
    """Return {section_name: sorted unique 12-hex-char line hashes}."""
    sections: dict[str, set[str]] = {}
    cur: str | None = None
    for raw in (text or '').replace('\r\n', '\n').split('\n'):
        line = raw.strip()
        if not line:
            continue
        m = SECTION_RE.match(line)
        if m:
            cur = m.group(1).strip()
            sections.setdefault(cur, set())
            continue
        if line.startswith('#') or line.startswith(';'):
            continue
        if cur is not None:
            sections[cur].add(_line_hash(line))
    return {k: sorted(v) for k, v in sections.items()}


def extract_script_urls(text: str) -> list[str]:
    """Extract unique https:// script-path URLs from a module."""
    urls: set[str] = set()
    for m in SCRIPT_PATH_RE.finditer(text or ''):
        url = m.group(1).strip().rstrip(')')
        if url.startswith('https://'):
            urls.add(url)
    return sorted(urls)


def _sort_key(name: str) -> tuple[int, str]:
    try:
        return (SECTION_ORDER.index(name), '')
    except ValueError:
        return (len(SECTION_ORDER), name)


def diff_section_hashes(
    prev: dict[str, list[str]] | None,
    curr: dict[str, list[str]] | None,
) -> dict[str, dict[str, int]]:
    """Compute per-section {added, removed} line counts between two hash maps."""
    a = {k: set(v) for k, v in (prev or {}).items()}
    b = {k: set(v) for k, v in (curr or {}).items()}
    out: dict[str, dict[str, int]] = {}
    for sec in sorted(set(a) | set(b), key=_sort_key):
        plus = len(b.get(sec, set()) - a.get(sec, set()))
        minus = len(a.get(sec, set()) - b.get(sec, set()))
        if plus or minus:
            out[sec] = {'added': plus, 'removed': minus}
    return out


def format_section_diff(diff: dict[str, dict[str, int]]) -> str:
    """Format a compact Chinese summary, e.g. 'Rule +0 -11 / Script +1 -0'."""
    labels = {
        'Rule': '规则',
        'URL Rewrite': '重写',
        'Map Local': '映射',
        'Header Rewrite': '请求头',
        'Body Rewrite': '响应体',
        'Script': '脚本',
        'MITM': 'MITM',
        'Panel': '面板',
        'General': '常规',
        'Host': '主机',
    }
    parts = [
        f"{labels.get(sec, sec)} +{vals['added']} -{vals['removed']}"
        for sec, vals in diff.items()
    ]
    return ' · '.join(parts)
