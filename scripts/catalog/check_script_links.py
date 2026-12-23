#!/usr/bin/env python3
"""Read-only probe for external script-path URLs referenced by synced modules.

Updates catalog/dist/status.json's `linkCheck` slice with aggregate counts:
- probed: total unique https:// script URLs checked
- dead:   HTTP 404 / 410 / 451 (definitively missing/removed)
- unknown: timeouts, 403/429, or transient network/5xx errors
- lastSuccessAt: UTC timestamp of this check run

Note: Link reachability does NOT prove runtime script correctness.
"""
from __future__ import annotations

import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import datetime as dt
import json
from pathlib import Path
import urllib.error
import urllib.request

DEAD_STATUSES = {404, 410, 451}
USER_AGENT = 'KolaFlow-catalog-link-check/1.0 (+https://github.com/KolaFlow/catalog)'


def _utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')


def _probe_one(url: str, timeout: float = 10.0) -> str:
    """Return 'ok', 'dead', or 'unknown'."""
    for method in ('HEAD', 'GET'):
        req = urllib.request.Request(url, method=method, headers={'User-Agent': USER_AGENT})
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                code = resp.status
                if 200 <= code < 400:
                    return 'ok'
                if code in DEAD_STATUSES:
                    return 'dead'
                return 'unknown'
        except urllib.error.HTTPError as exc:
            if exc.code == 405 and method == 'HEAD':
                continue
            if exc.code in DEAD_STATUSES:
                return 'dead'
            return 'unknown'
        except Exception:
            if method == 'HEAD':
                continue
            return 'unknown'
    return 'unknown'


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description='Probe external script URLs and update status.json')
    parser.add_argument('--urls-file', required=True, help='JSON file containing {"scriptUrls": [...]}')
    parser.add_argument('--status-file', default='catalog/dist/status.json')
    parser.add_argument('--workers', type=int, default=16)
    parser.add_argument('--timeout', type=float, default=10.0)
    args = parser.parse_args(argv)

    urls_path = Path(args.urls_file)
    if not urls_path.is_file():
        raise SystemExit(f'Missing urls file: {urls_path}')
    doc = json.loads(urls_path.read_text(encoding='utf-8'))
    urls = sorted({u for u in doc.get('scriptUrls', []) if isinstance(u, str) and u.startswith('https://')})

    ok_count = dead_count = unknown_count = 0
    if urls:
        with ThreadPoolExecutor(max_workers=max(1, args.workers)) as pool:
            futs = {pool.submit(_probe_one, u, args.timeout): u for u in urls}
            for fut in as_completed(futs):
                res = fut.result()
                if res == 'ok':
                    ok_count += 1
                elif res == 'dead':
                    dead_count += 1
                else:
                    unknown_count += 1

    status_path = Path(args.status_file)
    status = json.loads(status_path.read_text(encoding='utf-8')) if status_path.is_file() else {'schemaVersion': 1}
    status['schemaVersion'] = 1
    status['linkCheck'] = {
        'lastSuccessAt': _utc_now(),
        'probed': len(urls),
        'ok': ok_count,
        'dead': dead_count,
        'unknown': unknown_count,
        'note': '链接可达不代表脚本或模块功能有效。',
    }
    status_path.parent.mkdir(parents=True, exist_ok=True)
    status_path.write_text(json.dumps(status, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    print(f'Probed {len(urls)} script URLs: ok={ok_count} dead={dead_count} unknown={unknown_count}')
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
