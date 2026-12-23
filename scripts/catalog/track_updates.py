#!/usr/bin/env python3
"""Maintain pure-metadata sync status and module changelog alongside catalog shards.

Keeps catalog-index.json and SHARD_FIELDS completely untouched (zero breaking change
for downstream consumers), while writing two lightweight sidecar files:

- status.json:    latest sync/health timestamps and summary counts
- changelog.json: rolling list of module additions, updates, and removals
                  (metadata diffs only; never stores raw module text)
"""
from __future__ import annotations

import argparse
import datetime as dt
import json
from pathlib import Path
import sys
from typing import Any

try:
    import module_meta
except ImportError:
    module_meta = None

MAX_CHANGELOG_EVENTS = 500
TRACKED_FIELDS = (
    'name',
    'description',
    'version',
    'updatedAt',
    'categoryId',
    'rawUrl',
    'platforms',
    'requirements',
    'capabilities',
    'riskFlags',
    'status',
)


def _utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')


def _read_json(path: Path) -> Any:
    if not path.is_file():
        return None
    with path.open(encoding='utf-8') as f:
        return json.load(f)


def _write_json(path: Path, payload: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')


def _load_modules(snapshot_dir: Path) -> tuple[dict[str, Any], dict[str, dict[str, Any]]]:
    idx = _read_json(snapshot_dir / 'catalog-index.json')
    if not isinstance(idx, dict):
        raise SystemExit(f'Missing or invalid catalog-index.json in {snapshot_dir}')
    modules: dict[str, dict[str, Any]] = {}
    for entry in idx.get('shards', []):
        shard = _read_json(snapshot_dir / entry['file'])
        if not isinstance(shard, dict):
            continue
        fields = shard.get('fields', [])
        for row in shard.get('rows', []):
            if not isinstance(row, list) or len(row) != len(fields):
                continue
            item = dict(zip(fields, row))
            mod_id = item.get('id')
            if mod_id:
                modules[mod_id] = item
    return idx, modules


def _summarize_change(prev: dict[str, Any], curr: dict[str, Any], changed_fields: list[str]) -> str:
    if 'version' in changed_fields:
        pv = prev.get('version') or '无版本'
        cv = curr.get('version') or '无版本'
        return f'版本 {pv} → {cv}'
    if set(changed_fields).issubset({'description', 'name', 'categoryId', 'updatedAt'}):
        return '仅说明信息变化'
    if 'capabilities' in changed_fields or 'riskFlags' in changed_fields:
        return '能力或风险标记变化'
    if 'requirements' in changed_fields or 'platforms' in changed_fields:
        return '平台或依赖变化'
    if 'status' in changed_fields:
        return f'状态 {prev.get("status")} → {curr.get("status")}'
    if 'rawUrl' in changed_fields:
        return '上游链接变更'
    return '元数据更新'


def cmd_catalog(args: argparse.Namespace) -> None:
    out_dir = Path(args.out_dir)
    prev_dir = Path(args.prev_dir) if args.prev_dir else None

    idx, curr_mods = _load_modules(out_dir)
    prev_mods: dict[str, dict[str, Any]] = {}
    prev_status: dict[str, Any] = {}
    prev_changelog: dict[str, Any] = {'schemaVersion': 1, 'events': []}
    curr_meta = _read_json(Path(args.meta_file)) if args.meta_file else None
    prev_meta = _read_json(Path(args.prev_meta_file)) if args.prev_meta_file else None
    curr_sections = curr_meta.get('sectionsById', {}) if isinstance(curr_meta, dict) else {}
    prev_sections = prev_meta.get('sectionsById', {}) if isinstance(prev_meta, dict) else {}

    if prev_dir and (prev_dir / 'catalog-index.json').is_file():
        _, prev_mods = _load_modules(prev_dir)
        loaded_status = _read_json(prev_dir / 'status.json')
        if isinstance(loaded_status, dict):
            prev_status = loaded_status
        loaded_log = _read_json(prev_dir / 'changelog.json')
        if isinstance(loaded_log, dict) and isinstance(loaded_log.get('events'), list):
            prev_changelog = loaded_log

    now = idx.get('generatedAt') or _utc_now()
    new_events: list[dict[str, Any]] = []
    added_count = updated_count = removed_count = 0

    if prev_mods:
        curr_ids = set(curr_mods)
        prev_ids = set(prev_mods)

        for mod_id in sorted(curr_ids - prev_ids):
            m = curr_mods[mod_id]
            added_count += 1
            new_events.append({
                'id': mod_id,
                'kind': 'added',
                'detectedAt': now,
                'name': m.get('name', ''),
                'sourceId': m.get('sourceId', ''),
                'sourceName': m.get('sourceName', ''),
                'categoryId': m.get('categoryId', ''),
                'sourceUrl': m.get('sourceUrl', ''),
                'rawUrl': m.get('rawUrl', ''),
                'version': m.get('version', ''),
                'updatedAt': m.get('updatedAt', ''),
                'changeSummary': '新增收录',
                'fieldsChanged': [],
            })

        for mod_id in sorted(prev_ids - curr_ids):
            m = prev_mods[mod_id]
            removed_count += 1
            new_events.append({
                'id': mod_id,
                'kind': 'removed',
                'detectedAt': now,
                'name': m.get('name', ''),
                'sourceId': m.get('sourceId', ''),
                'sourceName': m.get('sourceName', ''),
                'categoryId': m.get('categoryId', ''),
                'sourceUrl': m.get('sourceUrl', ''),
                'rawUrl': m.get('rawUrl', ''),
                'prevVersion': m.get('version', ''),
                'version': '',
                'updatedAt': m.get('updatedAt', ''),
                'changeSummary': '上游已移除',
                'fieldsChanged': [],
            })

        for mod_id in sorted(curr_ids & prev_ids):
            pm = prev_mods[mod_id]
            cm = curr_mods[mod_id]
            changed = [f for f in TRACKED_FIELDS if pm.get(f) != cm.get(f)]
            sec_diff: dict[str, dict[str, int]] = {}
            if module_meta is not None and mod_id in curr_sections and mod_id in prev_sections:
                sec_diff = module_meta.diff_section_hashes(prev_sections[mod_id], curr_sections[mod_id])
            if not changed and not sec_diff:
                continue
            updated_count += 1
            summary_text = _summarize_change(pm, cm, changed)
            if sec_diff and module_meta is not None:
                diff_text = module_meta.format_section_diff(sec_diff)
                summary_text = diff_text if not changed or summary_text == '元数据更新' else f'{summary_text}（{diff_text}）'
            event: dict[str, Any] = {
                'id': mod_id,
                'kind': 'updated',
                'detectedAt': now,
                'name': cm.get('name', ''),
                'sourceId': cm.get('sourceId', ''),
                'sourceName': cm.get('sourceName', ''),
                'categoryId': cm.get('categoryId', ''),
                'sourceUrl': cm.get('sourceUrl', ''),
                'rawUrl': cm.get('rawUrl', ''),
                'prevVersion': pm.get('version', ''),
                'version': cm.get('version', ''),
                'updatedAt': cm.get('updatedAt', ''),
                'changeSummary': summary_text,
                'fieldsChanged': changed,
            }
            if sec_diff:
                event['sectionDiff'] = sec_diff
            new_events.append(event)

    merged_events = (new_events + list(prev_changelog.get('events', [])))[:MAX_CHANGELOG_EVENTS]
    changelog = {
        'schemaVersion': 1,
        'generatedAt': now,
        'events': merged_events,
    }
    _write_json(out_dir / 'changelog.json', changelog)

    summary = idx.get('summary', {})
    status = dict(prev_status)
    status['schemaVersion'] = 1
    status['catalog'] = {
        'lastSuccessAt': now,
        'snapshotVersion': idx.get('snapshotVersion', ''),
        'totalSources': int(summary.get('totalSources', 0)),
        'totalModules': int(summary.get('totalModules', 0)),
        'fallbackSources': len(summary.get('fallbackSources', [])),
        'unmappedCount': int(summary.get('unmappedCount', 0)),
        'added': added_count,
        'updated': updated_count,
        'removed': removed_count,
    }
    _write_json(out_dir / 'status.json', status)
    print(
        f'Updated status.json & changelog.json: '
        f'+{added_count} ~{updated_count} -{removed_count} (kept {len(merged_events)} events)'
    )


def cmd_ruleset(args: argparse.Namespace) -> None:
    status_path = Path(args.status_file)
    status = _read_json(status_path)
    if not isinstance(status, dict):
        status = {'schemaVersion': 1}
    baseline = _read_json(Path(args.baseline))
    total = len(baseline.get('rulesets', {})) if isinstance(baseline, dict) else 0
    status['ruleset'] = {
        'lastSuccessAt': _utc_now(),
        'totalRulesets': total,
        'exitCode': int(args.exit_code),
    }
    _write_json(status_path, status)
    print(f'Updated ruleset slice in {status_path}: {total} rulesets, exit={args.exit_code}')


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description='Update catalog status.json and changelog.json')
    sub = parser.add_subparsers(dest='cmd', required=True)

    p_cat = sub.add_parser('catalog', help='Update catalog status and module changelog from snapshot')
    p_cat.add_argument('--out-dir', required=True)
    p_cat.add_argument('--prev-dir', default='')
    p_cat.add_argument('--meta-file', default='')
    p_cat.add_argument('--prev-meta-file', default='')
    p_cat.set_defaults(func=cmd_catalog)

    p_rs = sub.add_parser('ruleset', help='Update ruleset check slice in status.json')
    p_rs.add_argument('--status-file', default='catalog/dist/status.json')
    p_rs.add_argument('--baseline', default='rulesets/baseline.json')
    p_rs.add_argument('--exit-code', type=int, default=0)
    p_rs.set_defaults(func=cmd_ruleset)

    args = parser.parse_args(argv)
    args.func(args)
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
