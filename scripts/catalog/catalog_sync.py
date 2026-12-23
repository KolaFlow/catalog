"""Multi-source module catalog adapter and immutable sharded snapshot builder.

Implements the Discussion #12 Option C architecture inside `miniapp-server`:
- `content-snapshot`: builds the self-developed module catalog from the approved
  immutable content snapshot in the server's private store (no ops checkout/input).
- `official-catalog`: legacy fixture adapter kept for offline unit tests only.
- `github-repo`: directly syncs first-party GitHub repositories via Trees API with
  blob-SHA incremental caching and `.sgmodule` header/section parsing.
- `community-queue`: ingests reviewed author submissions (only `reviewStatus == "approved"`
  enter public shards).

Outputs canonical columnar shards (`catalog-<sourceId>.json`, <= 512 KiB each),
`catalog-index.json`, and an internal `catalog-audit.json` (unmapped categories,
fallback warnings, review exclusions). Single-source failures isolate to that shard
and fall back to the previously verified shard without blocking healthy sources.
"""
import argparse
import base64
from concurrent.futures import ThreadPoolExecutor, as_completed
import datetime as dt
import hashlib
import json
from pathlib import Path
import re
import shutil
import sys
import time
import unicodedata
import urllib.error
import urllib.parse
import urllib.request

try:
    import content_snapshot
except ImportError:
    content_snapshot = None
try:
    import module_meta
except ImportError:
    module_meta = None
import strict_json

MAX_SHARD_BYTES = 512 * 1024  # 512 KiB single-file budget
MAX_JSON_BYTES = 4 << 20
SEMVER_RE = re.compile(r'^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$')
SOURCE_ID_RE = re.compile(r'^[a-z0-9][a-z0-9-]{0,47}$')
REPO_RE = re.compile(r'^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$')
SAFE_SLUG_RE = re.compile(r'[^a-z0-9._-]+')
HEADER_RE = re.compile(r'^#!([a-zA-Z0-9_-]+)\s*=\s*(.*)$')
SECTION_RE = re.compile(r'^\[([A-Za-z][A-Za-z0-9 _-]{0,48})\]\s*$')
SHA256_RE = re.compile(r'^[0-9a-f]{64}$')
MODULE_ID_RE = re.compile(r'^[a-z0-9][a-z0-9-]*:[A-Za-z0-9._~-]+$')

SOURCE_TYPES = {'official', 'third_party', 'community'}
ADAPTER_TYPES = {'content-snapshot', 'official-catalog', 'github-repo', 'community-queue'}
REVIEW_STATUSES = {'pending', 'approved', 'rejected', 'delisted'}
LIFECYCLE_STATUSES = {'active', 'deprecated', 'removed'}

SHARD_FIELDS = [
    'id',
    'sourceId',
    'sourceModuleId',
    'sourceType',
    'sourceName',
    'name',
    'description',
    'author',
    'maintainer',
    'categoryId',
    'rawCategory',
    'tags',
    'sourceUrl',
    'canonicalUrl',
    'rawUrl',
    'avatarOwner',
    'version',
    'updatedAt',
    'fetchedAt',
    'platforms',
    'requirements',
    'capabilities',
    'riskFlags',
    'status',
    'reviewStatus',
]


class CatalogError(ValueError):
    pass


def _fail(msg):
    raise CatalogError(msg)


def _sha256(data):
    return hashlib.sha256(data).hexdigest()


def _canonical_json_bytes(obj, *, compact=False):
    if compact:
        text = json.dumps(obj, ensure_ascii=False, separators=(',', ':')) + '\n'
    else:
        text = json.dumps(obj, ensure_ascii=False, indent=2, sort_keys=True) + '\n'
    return text.encode('utf-8')


def _is_safe_https_url(value):
    if not isinstance(value, str) or not value:
        return False
    try:
        parsed = urllib.parse.urlsplit(value)
    except ValueError:
        return False
    if parsed.scheme != 'https' or not parsed.netloc:
        return False
    if parsed.username or parsed.password or parsed.fragment or parsed.query:
        return False
    return True


def _utc_now_iso():
    return dt.datetime.now(dt.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')


def validate_taxonomy(doc):
    if not isinstance(doc, dict):
        _fail('taxonomy must be an object')
    required = {
        'schemaVersion', 'version', 'categories', 'sourceTypes',
        'reviewStatuses', 'lifecycleStatuses', 'legacyMappings',
    }
    if set(doc) != required:
        _fail('taxonomy keys mismatch: ' + ', '.join(sorted(set(doc) ^ required)))
    if doc['schemaVersion'] != 1 or isinstance(doc['schemaVersion'], bool):
        _fail('taxonomy schemaVersion must be 1')
    if not isinstance(doc['version'], str) or not SEMVER_RE.match(doc['version']):
        _fail('taxonomy version must be semver')
    cat_ids = set()
    for cat in doc['categories']:
        if not isinstance(cat, dict) or not {'id', 'label', 'description', 'order', 'icon'} <= set(cat):
            _fail('invalid category entry in taxonomy')
        cid = cat['id']
        if cid in cat_ids:
            _fail('duplicate category id: ' + cid)
        cat_ids.add(cid)
    st_ids = {s['id'] for s in doc['sourceTypes'] if isinstance(s, dict) and 'id' in s}
    if not st_ids or not st_ids <= SOURCE_TYPES:
        _fail('invalid sourceTypes in taxonomy')
    lm = doc['legacyMappings']
    allowed_lm_keys = {'categories', 'moduleOverrides', 'tagRules', 'sourceDefaults', 'keywordRules'}
    required_lm_keys = {'categories', 'moduleOverrides', 'tagRules'}
    if not isinstance(lm, dict) or not required_lm_keys <= set(lm) or not set(lm) <= allowed_lm_keys:
        _fail('invalid legacyMappings in taxonomy')
    for target in lm['categories'].values():
        if target not in cat_ids:
            _fail('legacyMappings.categories points to unknown categoryId: ' + str(target))
    for target in lm['moduleOverrides'].values():
        if target not in cat_ids:
            _fail('legacyMappings.moduleOverrides points to unknown categoryId: ' + str(target))
    for target in lm.get('sourceDefaults', {}).values():
        if target not in cat_ids:
            _fail('legacyMappings.sourceDefaults points to unknown categoryId: ' + str(target))
    for rule in lm['tagRules']:
        if rule.get('targetCategoryId') not in cat_ids:
            _fail('tagRule points to unknown categoryId: ' + str(rule.get('targetCategoryId')))
    for rule in lm.get('keywordRules', []):
        if rule.get('targetCategoryId') not in cat_ids:
            _fail('keywordRule points to unknown categoryId: ' + str(rule.get('targetCategoryId')))
    return doc


def validate_sources(doc):
    if not isinstance(doc, dict) or set(doc) != {'schemaVersion', 'sources'}:
        _fail('sources config must have schemaVersion and sources')
    if doc['schemaVersion'] != 1 or isinstance(doc['schemaVersion'], bool):
        _fail('sources schemaVersion must be 1')
    if not isinstance(doc['sources'], list):
        _fail('sources must be a list')
    seen = set()
    for entry in doc['sources']:
        if not isinstance(entry, dict):
            _fail('source entry must be an object')
        for key in ('sourceId', 'sourceType', 'adapter', 'name', 'enabled'):
            if key not in entry:
                _fail('source entry missing required field: ' + key)
        sid = entry['sourceId']
        if not isinstance(sid, str) or not SOURCE_ID_RE.match(sid):
            _fail('invalid sourceId: ' + repr(sid))
        if sid in seen:
            _fail('duplicate sourceId: ' + sid)
        seen.add(sid)
        if entry['sourceType'] not in SOURCE_TYPES:
            _fail('invalid sourceType for %s: %r' % (sid, entry['sourceType']))
        if entry['adapter'] not in ADAPTER_TYPES:
            _fail('invalid adapter for %s: %r' % (sid, entry['adapter']))
        if not isinstance(entry['enabled'], bool):
            _fail('enabled must be boolean for ' + sid)
        if entry['adapter'] == 'github-repo':
            repo = entry.get('repo')
            branch = entry.get('branch')
            if not isinstance(repo, str) or not REPO_RE.match(repo):
                _fail('github-repo source %s requires valid owner/repo' % sid)
            if not isinstance(branch, str) or not branch.strip():
                _fail('github-repo source %s requires explicit branch' % sid)
    return doc


def validate_legacy_aliases(doc):
    if not isinstance(doc, dict) or set(doc) != {'schemaVersion', 'aliases'}:
        _fail('legacy aliases must have schemaVersion and aliases')
    if doc['schemaVersion'] != 1 or isinstance(doc['schemaVersion'], bool):
        _fail('legacy aliases schemaVersion must be 1')
    aliases = doc['aliases']
    if not isinstance(aliases, dict):
        _fail('aliases must be an object')
    for old_id, new_id in aliases.items():
        if not isinstance(old_id, str) or not MODULE_ID_RE.match(old_id):
            _fail('invalid legacy alias key: ' + repr(old_id))
        if not isinstance(new_id, str) or not MODULE_ID_RE.match(new_id):
            _fail('invalid legacy alias target: ' + repr(new_id))
        if old_id == new_id:
            _fail('self-referencing legacy alias: ' + old_id)
    return doc


def make_source_module_id(rel_path):
    stem = rel_path.replace('\\', '/').strip('/')
    if stem.lower().endswith('.sgmodule'):
        stem = stem[:-9]
    lower = stem.lower().replace('/', '--')
    cleaned = SAFE_SLUG_RE.sub('-', lower).strip('-.')
    if not cleaned:
        return 'm-' + _sha256(stem.encode('utf-8'))[:10]
    if cleaned != lower or len(cleaned) > 64:
        suffix = _sha256(stem.encode('utf-8'))[:8]
        return (cleaned[:55].rstrip('-.') or 'm') + '-' + suffix
    return cleaned


def map_category(raw_category, tags, module_id, taxonomy, *, source_id='', name='', description=''):
    """Map raw category + tags + optional metadata to canonical categoryId. Returns (categoryId, is_unmapped)."""
    cat_ids = {c['id'] for c in taxonomy['categories']}
    lm = taxonomy['legacyMappings']
    raw = (raw_category or '').strip()
    tag_set = {str(t).strip() for t in (tags or []) if str(t).strip()}

    if module_id in lm['moduleOverrides']:
        return lm['moduleOverrides'][module_id], False

    for rule in lm['tagRules']:
        if rule['whenRawCategory'] == raw and tag_set.intersection(rule['hasAnyTag']):
            return rule['targetCategoryId'], False

    if raw in lm['categories']:
        return lm['categories'][raw], False

    if raw in cat_ids:
        return raw, False

    source_defaults = lm.get('sourceDefaults', {})
    if not raw and source_id in source_defaults:
        return source_defaults[source_id], False

    haystack = (' '.join([raw, name or '', ' '.join(tag_set), (description or '')[:200]])).lower()
    for rule in lm.get('keywordRules', []):
        if any(str(kw).lower() in haystack for kw in rule.get('keywords', [])):
            return rule['targetCategoryId'], False

    if source_id in source_defaults:
        return source_defaults[source_id], False

    return 'uncategorized', True


def parse_sgmodule(text, rel_path, source_cfg, *, fetched_at=None, updated_at='', blob_sha=''):
    headers = {}
    sections = []
    seen_sections = set()
    for raw_line in text.splitlines():
        line = raw_line.strip()
        if not line:
            continue
        hm = HEADER_RE.match(line)
        if hm:
            key = hm.group(1).strip().lower()
            val = hm.group(2).strip()
            if key and key not in headers:
                headers[key] = val
            continue
        sm = SECTION_RE.match(line)
        if sm:
            sec = sm.group(1).strip()
            norm = sec.lower()
            if norm not in seen_sections:
                seen_sections.add(norm)
                sections.append(sec)

    owner_repo = source_cfg['repo']
    owner = source_cfg.get('owner') or owner_repo.split('/', 1)[0]
    branch = source_cfg['branch']
    norm_path = rel_path.replace('\\', '/').lstrip('/')
    quoted_path = urllib.parse.quote(norm_path, safe='/')

    source_id = source_cfg['sourceId']
    source_module_id = make_source_module_id(norm_path)
    module_id = '%s:%s' % (source_id, source_module_id)

    tags = [t.strip() for t in re.split(r'[,，]', headers.get('tags', '')) if t.strip()]
    system_raw = headers.get('system', '').lower()
    platforms = []
    if system_raw:
        if 'ios' in system_raw:
            platforms.append('Surge iOS')
        if 'mac' in system_raw:
            platforms.append('Surge macOS')
    if not platforms:
        platforms = ['Surge iOS', 'Surge macOS']

    capabilities = []
    requirements = []
    risk_flags = []
    if 'mitm' in seen_sections:
        capabilities.append('MITM')
        requirements.append('需要开启 MITM 并信任 Surge CA')
        risk_flags.append('mitm_decrypt')
    if 'script' in seen_sections:
        capabilities.append('Script')
        requirements.append('包含脚本执行')
        risk_flags.append('remote_script')
    if 'panel' in seen_sections:
        capabilities.append('Panel')
    if 'rule' in seen_sections:
        capabilities.append('Rule')
    if 'url rewrite' in seen_sections:
        capabilities.append('URL Rewrite')
    if 'map local' in seen_sections:
        capabilities.append('Map Local')
    if headers.get('arguments'):
        capabilities.append('可配参数')
    if source_cfg['sourceType'] != 'official':
        risk_flags.append('external_source')
    name = headers.get('name') or Path(norm_path).stem
    for extra in derive_extra_risk_flags(name=name, desc=headers.get('desc', ''), category=headers.get('category', ''), tags=tags):
        if extra not in risk_flags:
            risk_flags.append(extra)
    return {
        'id': module_id,
        'sourceId': source_id,
        'sourceModuleId': source_module_id,
        'sourceType': source_cfg['sourceType'],
        'sourceName': source_cfg['name'],
        'name': name,
        'description': headers.get('desc', ''),
        'author': headers.get('author') or owner,
        'maintainer': owner,
        'rawCategory': headers.get('category', ''),
        'tags': tags,
        'sourceUrl': source_cfg.get('homepage') or ('https://github.com/' + owner_repo),
        'canonicalUrl': 'https://github.com/%s/blob/%s/%s' % (owner_repo, urllib.parse.quote(branch, safe=''), quoted_path),
        'rawUrl': 'https://raw.githubusercontent.com/%s/%s/%s' % (owner_repo, urllib.parse.quote(branch, safe=''), quoted_path),
        'avatarOwner': owner,
        'version': headers.get('version', ''),
        'updatedAt': updated_at or '',
        'fetchedAt': fetched_at or _utc_now_iso(),
        'platforms': platforms,
        'requirements': requirements,
        'capabilities': capabilities,
        'riskFlags': risk_flags,
        'status': 'active',
        'reviewStatus': 'approved',
        '_blobSha': blob_sha,
    }


_RISK_COOKIE_RE = re.compile(
    r'(?:cookie\s*(?:抓取|捕获|获取)|(?:抓取|获取|捕获)\s*(?:cookie|token|令牌|凭据)|boxjs|token\s*(?:抓取|捕获)|cookie_capture)',
    re.IGNORECASE,
)
_RISK_UNLOCK_RE = re.compile(
    r'(?:解锁|unlock|内购|收据校验|会员伪装|破解|(?:^|[\s\-_])(?:vip|svip|pro)\s*(?:解锁|增强)|product\s*status)',
    re.IGNORECASE,
)
_CANONICAL_SUFFIX_RE = re.compile(
    r'(?:\s*(?:去广告|净化|解锁|增强|签到|面板|脚本|模块|助手|完整版|精简版|综合版|扩展|规则|插件|adblock|ad-block|adfree|enhance|unlock|checkin|panel|script|module|lite|pro|plus|vip|svip)\s*)+$',
    re.IGNORECASE,
)


def derive_extra_risk_flags(name='', desc='', category='', tags=()):
    """Derive declarative risk flags (cookie_capture / unlock) from module metadata."""
    haystack = ' '.join([str(name or ''), str(desc or ''), str(category or ''), *(str(t) for t in (tags or ()))])
    flags = []
    if _RISK_COOKIE_RE.search(haystack):
        flags.append('cookie_capture')
    if _RISK_UNLOCK_RE.search(haystack):
        flags.append('unlock')
    return flags


def canonical_app_id(name, fallback=''):
    """Compute a stable grouping key for same-App variant folding without mutating shard v1 schema."""
    raw = unicodedata.normalize('NFKC', str(name or '')).strip()
    # Strip trailing version tags like "v1.2.3" or parenthetical notes before suffix trimming.
    cleaned = re.sub(r'[（(][^）)]*[）)]', ' ', raw)
    cleaned = re.sub(r'\bv\d+(?:\.\d+)*\b', ' ', cleaned, flags=re.IGNORECASE)
    cleaned = re.sub(r'\s+', ' ', cleaned).strip()
    for _ in range(3):
        next_cleaned = _CANONICAL_SUFFIX_RE.sub('', cleaned).strip(' -_·|:：/\\')
        if next_cleaned == cleaned or not next_cleaned:
            break
        cleaned = next_cleaned
    slug = re.sub(r'[\s\-_·|:：/\\]+', '', cleaned.lower())
    if slug:
        return slug
    return re.sub(r'[^a-z0-9\u4e00-\u9fff]+', '', str(fallback or '').lower())


def group_catalog_variants(records):
    """Group catalog records by canonical_app_id, keeping official modules first (Scheme B)."""
    groups = {}
    for rec in records or ():
        key = canonical_app_id(rec.get('name', ''), rec.get('sourceModuleId') or rec.get('id', ''))
        groups.setdefault(key, []).append(rec)
    out = []
    for key, items in groups.items():
        items.sort(key=lambda r: (
            0 if r.get('sourceType') == 'official' else 1,
            '' if not r.get('updatedAt') else '0',
            # Newer updatedAt first (lexicographic ISO date descending via inverted ord tuple).
            tuple(-ord(ch) for ch in str(r.get('updatedAt') or '')),
            str(r.get('id') or ''),
        ))
        out.append({'canonicalAppId': key, 'primary': items[0], 'variants': items})
    out.sort(key=lambda g: (0 if g['primary'].get('sourceType') == 'official' else 1, g['canonicalAppId']))
    return out


class GitHubClient:
    """Minimal GitHub REST client for reading public repo trees and blobs."""

    def __init__(self, token=None, timeout=30):
        self.token = token
        self.timeout = timeout

    def _get_json(self, url):
        headers = {
            'Accept': 'application/vnd.github+json',
            'User-Agent': 'KolaFlow-catalog-sync/1',
        }
        if self.token:
            headers['Authorization'] = 'Bearer ' + self.token
        last_err = None
        for attempt in range(3):
            try:
                req = urllib.request.Request(url, headers=headers)
                with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                    return json.loads(resp.read().decode('utf-8'))
            except Exception as exc:
                last_err = exc
                if attempt < 2:
                    time.sleep(0.5 * (attempt + 1))
        raise last_err

    def get_tree(self, repo, branch):
        quoted_branch = urllib.parse.quote(branch, safe='')
        url = 'https://api.github.com/repos/%s/git/trees/%s?recursive=1' % (repo, quoted_branch)
        return self._get_json(url)

    def get_blob_text(self, repo, blob_sha):
        url = 'https://api.github.com/repos/%s/git/blobs/%s' % (repo, blob_sha)
        data = self._get_json(url)
        if data.get('encoding') != 'base64':
            _fail('unsupported blob encoding: %r' % (data.get('encoding'),))
        return base64.b64decode(data['content']).decode('utf-8')


def _path_allowed(rel_path, paths, exclude):
    norm = rel_path.replace('\\', '/').lstrip('/')
    if not norm.lower().endswith('.sgmodule'):
        return False
    if paths:
        if not any(norm.startswith(p.lstrip('/')) for p in paths):
            return False
    if exclude:
        if any(norm.startswith(p.lstrip('/')) or norm == p.lstrip('/') for p in exclude):
            return False
    return True


def _adapt_official(source_cfg, official_catalog, fetched_at):
    if not isinstance(official_catalog, dict) or not isinstance(official_catalog.get('modules'), list):
        _fail('official catalog missing modules list')
    records = []
    for mod in official_catalog['modules']:
        slug = str(mod.get('slug') or '').strip()
        if not slug:
            _fail('official module missing slug: %r' % (mod.get('name'),))
        mid = '%s:%s' % (source_cfg['sourceId'], slug)
        abilities = list(mod.get('abilities') or [])
        requirements = []
        risk_flags = []
        mitm_text = str(mod.get('mitm') or '')
        if 'MITM' in abilities or (mitm_text and mitm_text not in ('不需要', '不涉及')):
            requirements.append('MITM: ' + (mitm_text or '按需开启'))
            risk_flags.append('mitm_decrypt')
        raw_url = str(mod.get('rawUrl') or '')
        if not _is_safe_https_url(raw_url):
            _fail('official module %s has invalid rawUrl' % mid)
        if 'KolaFlow/ops' in raw_url or 'BaiduriYe/KolaFlow' in raw_url:
            _fail('official module %s rawUrl depends on a private path' % mid)
        source_url = str(mod.get('sourceUrl') or 'https://t.me/kolaflow_bot')
        if not _is_safe_https_url(source_url):
            _fail('official module %s has invalid sourceUrl' % mid)
        records.append({
            'id': mid,
            'sourceId': source_cfg['sourceId'],
            'sourceModuleId': slug,
            'sourceType': 'official',
            'sourceName': source_cfg['name'],
            'name': str(mod.get('name') or slug),
            'description': str(mod.get('desc') or ''),
            'author': str(mod.get('author') or 'KolaFlow'),
            'maintainer': 'KolaFlow',
            'rawCategory': str(mod.get('category') or ''),
            'tags': [str(t) for t in (mod.get('tags') or []) if str(t).strip()],
            'sourceUrl': source_url,
            'canonicalUrl': raw_url,
            'rawUrl': raw_url,
            'avatarOwner': 'KolaFlow',
            'version': str(mod.get('version') or ''),
            'updatedAt': str(mod.get('updated') or ''),
            'fetchedAt': fetched_at,
            'platforms': ['Surge iOS', 'Surge macOS'],
            'requirements': requirements,
            'capabilities': abilities,
            'riskFlags': risk_flags,
            'status': str(mod.get('status') or 'active'),
            'reviewStatus': 'approved',
        })
    return records, str(official_catalog.get('build') or '')


def _adapt_github_repo(source_cfg, github_client, fetched_at, blob_cache, max_workers=12):
    if github_client is None:
        _fail('github client is required for github-repo adapter')
    repo = source_cfg['repo']
    branch = source_cfg['branch']
    tree_doc = github_client.get_tree(repo, branch)
    tree = tree_doc.get('tree')
    if not isinstance(tree, list):
        _fail('github tree response missing list for ' + repo)
    paths = source_cfg.get('paths') or []
    exclude = source_cfg.get('exclude') or []
    src_cache = blob_cache.setdefault(source_cfg['sourceId'], {}) if blob_cache is not None else None
    meta_cache = blob_cache.setdefault('__meta__', {}).setdefault(source_cfg['sourceId'], {}) if (blob_cache is not None and module_meta is not None) else None
    records = []
    to_fetch = []
    for item in tree:
        if item.get('type') != 'blob':
            continue
        rel_path = item.get('path', '')
        if not _path_allowed(rel_path, paths, exclude):
            continue
        sha = str(item.get('sha') or '')
        has_meta = (meta_cache is None) or (sha in meta_cache)
        if src_cache is not None and sha and sha in src_cache and has_meta:
            cached = dict(src_cache[sha])
            cached['fetchedAt'] = fetched_at
            records.append(cached)
        else:
            to_fetch.append((rel_path, sha))

    def _fetch_one(pair):
        rel_path, sha = pair
        text = github_client.get_blob_text(repo, sha)
        parsed = parse_sgmodule(text, rel_path, source_cfg, fetched_at=fetched_at, blob_sha=sha)
        meta_entry = None
        if module_meta is not None:
            meta_entry = {
                'id': parsed['id'],
                'sections': module_meta.parse_section_hashes(text),
                'scriptUrls': module_meta.extract_script_urls(text),
            }
        return sha, parsed, meta_entry

    if len(to_fetch) == 1 or max_workers <= 1:
        for pair in to_fetch:
            sha, parsed, meta_entry = _fetch_one(pair)
            if src_cache is not None and sha:
                src_cache[sha] = dict(parsed)
            if meta_cache is not None and sha and meta_entry is not None:
                meta_cache[sha] = meta_entry
            records.append(parsed)
    elif to_fetch:
        with ThreadPoolExecutor(max_workers=min(max_workers, len(to_fetch))) as pool:
            futures = [pool.submit(_fetch_one, pair) for pair in to_fetch]
            for fut in as_completed(futures):
                sha, parsed, meta_entry = fut.result()
                if src_cache is not None and sha:
                    src_cache[sha] = dict(parsed)
                if meta_cache is not None and sha and meta_entry is not None:
                    meta_cache[sha] = meta_entry
                records.append(parsed)
    return records, str(tree_doc.get('sha') or branch)


def _adapt_community(source_cfg, community_doc, fetched_at):
    if not isinstance(community_doc, dict) or not isinstance(community_doc.get('submissions'), list):
        _fail('community submissions missing list')
    records = []
    for item in community_doc['submissions']:
        smid = str(item.get('sourceModuleId') or '').strip()
        if not smid:
            _fail('community submission missing sourceModuleId')
        records.append({
            'id': '%s:%s' % (source_cfg['sourceId'], smid),
            'sourceId': source_cfg['sourceId'],
            'sourceModuleId': smid,
            'sourceType': 'community',
            'sourceName': source_cfg['name'],
            'name': str(item.get('name') or smid),
            'description': str(item.get('description') or ''),
            'author': str(item.get('author') or ''),
            'maintainer': str(item.get('maintainer') or item.get('author') or ''),
            'rawCategory': str(item.get('category') or ''),
            'tags': [str(t) for t in (item.get('tags') or []) if str(t).strip()],
            'sourceUrl': str(item.get('canonicalUrl') or item.get('rawUrl') or ''),
            'canonicalUrl': str(item.get('canonicalUrl') or item.get('rawUrl') or ''),
            'rawUrl': str(item.get('rawUrl') or ''),
            'avatarOwner': str(item.get('avatarOwner') or ''),
            'version': str(item.get('version') or ''),
            'updatedAt': str(item.get('updatedAt') or ''),
            'fetchedAt': fetched_at,
            'platforms': list(item.get('platforms') or ['Surge iOS', 'Surge macOS']),
            'requirements': list(item.get('requirements') or []),
            'capabilities': list(item.get('capabilities') or []),
            'riskFlags': list(item.get('riskFlags') or ['external_source']),
            'status': str(item.get('status') or 'active'),
            'reviewStatus': str(item.get('reviewStatus') or 'pending'),
        })
    return records, 'community-queue'


def _encode_shard(source_id, records):
    rows = [[rec.get(field) for field in SHARD_FIELDS] for rec in records]
    payload = {'v': 1, 'sourceId': source_id, 'fields': SHARD_FIELDS, 'rows': rows}
    raw = _canonical_json_bytes(payload, compact=True)
    if len(raw) > MAX_SHARD_BYTES:
        _fail('shard %s exceeds 512 KiB budget (%d bytes)' % (source_id, len(raw)))
    return raw


def _encode_shards(source_id, records):
    """Encode records into 1 shard when <= 512 KiB, or deterministic -pN shards otherwise."""
    rows = [[rec.get(field) for field in SHARD_FIELDS] for rec in records]
    single = _canonical_json_bytes({'v': 1, 'sourceId': source_id, 'fields': SHARD_FIELDS, 'rows': rows}, compact=True)
    if len(single) <= MAX_SHARD_BYTES:
        return [('catalog-%s.json' % source_id, single, len(rows), None, None)]
    chunks = []
    current = []
    for row in rows:
        candidate = current + [row]
        raw = _canonical_json_bytes({'v': 1, 'sourceId': source_id, 'fields': SHARD_FIELDS, 'rows': candidate}, compact=True)
        if len(raw) <= MAX_SHARD_BYTES:
            current = candidate
        else:
            if not current:
                _fail('single record in %s exceeds 512 KiB budget' % source_id)
            chunks.append(current)
            single_row = _canonical_json_bytes({'v': 1, 'sourceId': source_id, 'fields': SHARD_FIELDS, 'rows': [row]}, compact=True)
            if len(single_row) > MAX_SHARD_BYTES:
                _fail('single record in %s exceeds 512 KiB budget' % source_id)
            current = [row]
    if current:
        chunks.append(current)
    total_parts = len(chunks)
    out = []
    for i, chunk in enumerate(chunks, 1):
        raw = _canonical_json_bytes({'v': 1, 'sourceId': source_id, 'fields': SHARD_FIELDS, 'rows': chunk}, compact=True)
        out.append(('catalog-%s-p%d.json' % (source_id, i), raw, len(chunk), i, total_parts))
    return out


def _load_previous_shards(previous_dir, source_id):
    if not previous_dir:
        return None
    prev_root = Path(previous_dir)
    idx_path = prev_root / 'catalog-index.json'
    if not idx_path.is_file():
        return None
    idx_doc = strict_json.loads_strict(idx_path.read_bytes(), max_bytes=MAX_JSON_BYTES)
    entries = [s for s in idx_doc.get('shards', []) if s.get('sourceId') == source_id]
    if not entries:
        return None
    loaded = []
    for entry in entries:
        shard_path = prev_root / entry['file']
        if not shard_path.is_file() or shard_path.is_symlink():
            return None
        raw = shard_path.read_bytes()
        if len(raw) != entry['bytes'] or _sha256(raw) != entry['sha256'] or len(raw) > MAX_SHARD_BYTES:
            return None
        loaded.append((raw, entry))
    return loaded


def build_snapshot(
    taxonomy,
    sources_doc,
    output_dir,
    *,
    official_catalog=None,
    content_store=None,
    environment='production',
    community_submissions=None,
    github_client=None,
    previous_dir=None,
    blob_cache=None,
    generated_at=None,
    snapshot_version=None,
    inputs=None,
    max_workers=12,
    verbose=False,
):
    validate_taxonomy(taxonomy)
    validate_sources(sources_doc)
    out = Path(output_dir)
    out.mkdir(parents=True, exist_ok=True)
    now = generated_at or _utc_now_iso()
    taxonomy_bytes = _canonical_json_bytes(taxonomy)
    taxonomy_sha = _sha256(taxonomy_bytes)

    shards = []
    unmapped = []
    warnings = []
    fallback_sources = []
    excluded_by_review = 0
    total_modules = 0
    seen_sources = set()
    resolved_inputs = dict(inputs or {})
    snapshot_catalog = None
    snapshot_id = None

    for source_cfg in sources_doc['sources']:
        sid = source_cfg['sourceId']
        if not source_cfg['enabled']:
            continue
        adapter = source_cfg['adapter']
        min_modules = int(source_cfg.get('minModules') or 0)
        try:
            if adapter == 'content-snapshot':
                if content_snapshot is None:
                    _fail('content_snapshot module is unavailable in public catalog sync')
                if content_store is None:
                    _fail('content-store is required for content-snapshot adapter')
                if snapshot_catalog is None:
                    snapshot = content_snapshot.resolve_approved(content_store, environment)
                    snapshot_id = snapshot['snapshotId']
                    snapshot_catalog = content_snapshot.build_official_catalog(snapshot)
                raw_records, source_ref = _adapt_official(source_cfg, snapshot_catalog, now)
            elif adapter == 'official-catalog':
                raw_records, source_ref = _adapt_official(source_cfg, official_catalog, now)
            elif adapter == 'github-repo':
                raw_records, source_ref = _adapt_github_repo(source_cfg, github_client, now, blob_cache, max_workers=max_workers)
            elif adapter == 'community-queue':
                raw_records, source_ref = _adapt_community(source_cfg, community_submissions, now)
            else:
                _fail('unknown adapter: ' + adapter)

            kept = []
            seen_ids = set()
            for rec in raw_records:
                rec.pop('_blobSha', None)
                review = rec.get('reviewStatus')
                status = rec.get('status')
                if review != 'approved' or status == 'removed':
                    excluded_by_review += 1
                    continue
                if review not in REVIEW_STATUSES or status not in LIFECYCLE_STATUSES:
                    excluded_by_review += 1
                    warnings.append('%s: invalid status/review for %s' % (sid, rec.get('id')))
                    continue
                if not _is_safe_https_url(rec.get('rawUrl')):
                    warnings.append('%s: skipped invalid rawUrl for %s' % (sid, rec.get('id')))
                    continue
                mid = rec['id']
                if mid in seen_ids:
                    warnings.append('%s: duplicate module id dropped: %s' % (sid, mid))
                    continue
                seen_ids.add(mid)
                category_id, is_unmapped = map_category(
                    rec.get('rawCategory', ''),
                    rec.get('tags', []),
                    mid,
                    taxonomy,
                    source_id=sid,
                    name=rec.get('name', ''),
                    description=rec.get('description', ''),
                )
                rec['categoryId'] = category_id
                if is_unmapped:
                    unmapped.append({
                        'id': mid,
                        'sourceId': sid,
                        'rawCategory': rec.get('rawCategory', ''),
                        'name': rec.get('name', ''),
                    })
                kept.append(rec)

            kept.sort(key=lambda item: item['id'])
            if len(kept) < min_modules:
                _fail('source %s yielded %d modules, below minModules %d' % (sid, len(kept), min_modules))

            encoded_parts = _encode_shards(sid, kept)
            resolved_inputs[sid] = source_ref
            seen_sources.add(sid)
            for file_name, raw_shard, count, part_idx, total_parts in encoded_parts:
                (out / file_name).write_bytes(raw_shard)
                entry = {
                    'sourceId': sid,
                    'sourceType': source_cfg['sourceType'],
                    'name': source_cfg['name'],
                    'file': file_name,
                    'sha256': _sha256(raw_shard),
                    'bytes': len(raw_shard),
                    'count': count,
                    'fallbackUsed': False,
                    'sourceRef': source_ref,
                }
                if part_idx is not None:
                    entry['part'] = part_idx
                    entry['parts'] = total_parts
                shards.append(entry)
            total_modules += len(kept)
            if verbose:
                print('[sync] %s: ok (%d modules, %d shard(s))' % (sid, len(kept), len(encoded_parts)), file=sys.stderr, flush=True)
        except Exception as exc:
            msg = '%s: sync failed (%s)' % (sid, exc)
            prev_parts = _load_previous_shards(previous_dir, sid)
            if prev_parts is not None:
                fallback_sources.append(sid)
                warnings.append(msg + '; fell back to previous verified shard')
                seen_sources.add(sid)
                for raw_shard, prev_entry in prev_parts:
                    file_name = prev_entry['file']
                    (out / file_name).write_bytes(raw_shard)
                    item = {
                        'sourceId': sid,
                        'sourceType': prev_entry['sourceType'],
                        'name': prev_entry['name'],
                        'file': file_name,
                        'sha256': prev_entry['sha256'],
                        'bytes': prev_entry['bytes'],
                        'count': prev_entry['count'],
                        'fallbackUsed': True,
                        'sourceRef': prev_entry.get('sourceRef', ''),
                        'warning': str(exc),
                    }
                    if 'part' in prev_entry:
                        item['part'] = prev_entry['part']
                        item['parts'] = prev_entry['parts']
                    shards.append(item)
                    total_modules += prev_entry['count']
            else:
                warnings.append(msg + '; no previous shard available')
            if verbose:
                print('[sync] %s: FAILED (%s)' % (sid, exc), file=sys.stderr, flush=True)

    digest_input = _canonical_json_bytes({
        'taxonomySha256': taxonomy_sha,
        'shards': [(s['sourceId'], s['file'], s['sha256']) for s in shards],
    })
    snap_ver = snapshot_version or ('snap-' + _sha256(digest_input)[:12])

    index_doc = {
        'schemaVersion': 1,
        'snapshotVersion': snap_ver,
        'generatedAt': now,
        'taxonomyVersion': taxonomy['version'],
        'taxonomySha256': taxonomy_sha,
        'inputs': resolved_inputs,
        'categories': taxonomy['categories'],
        'sourceTypes': taxonomy['sourceTypes'],
        'shards': shards,
        'summary': {
            'totalModules': total_modules,
            'totalSources': len(seen_sources),
            'unmappedCount': len(unmapped),
            'excludedByReview': excluded_by_review,
            'fallbackSources': fallback_sources,
        },
    }
    audit_doc = {
        'schemaVersion': 1,
        'snapshotVersion': snap_ver,
        'generatedAt': now,
        'unmapped': unmapped,
        'warnings': warnings,
        'excludedByReview': excluded_by_review,
        'fallbackSources': fallback_sources,
    }
    (out / 'catalog-index.json').write_bytes(_canonical_json_bytes(index_doc))
    (out / 'catalog-audit.json').write_bytes(_canonical_json_bytes(audit_doc))
    return index_doc, audit_doc


def verify_snapshot(snapshot_dir):
    root = Path(snapshot_dir)
    idx_path = root / 'catalog-index.json'
    if not idx_path.is_file() or idx_path.is_symlink():
        _fail('missing catalog-index.json')
    index_doc = strict_json.loads_strict(idx_path.read_bytes(), max_bytes=MAX_JSON_BYTES)
    required = {
        'schemaVersion', 'snapshotVersion', 'generatedAt', 'taxonomyVersion',
        'taxonomySha256', 'inputs', 'categories', 'sourceTypes', 'shards', 'summary',
    }
    if set(index_doc) != required:
        _fail('catalog-index.json keys mismatch')
    if index_doc['schemaVersion'] != 1 or not SHA256_RE.match(index_doc['taxonomySha256']):
        _fail('invalid catalog-index.json header')

    expected_files = set()
    seen_ids = set()
    seen_sources = set()
    total = 0
    for entry in index_doc['shards']:
        fname = entry['file']
        if not re.match(r'^catalog-[a-z0-9][a-z0-9-]*(?:-p[1-9][0-9]*)?\.json$', fname):
            _fail('invalid shard filename: ' + repr(fname))
        if fname in expected_files:
            _fail('duplicate shard file in index: ' + fname)
        expected_files.add(fname)
        seen_sources.add(entry['sourceId'])
        shard_path = root / fname
        if not shard_path.is_file() or shard_path.is_symlink():
            _fail('missing or symlinked shard: ' + fname)
        raw = shard_path.read_bytes()
        if len(raw) > MAX_SHARD_BYTES:
            _fail('shard exceeds 512 KiB: ' + fname)
        if len(raw) != entry['bytes']:
            _fail('shard byte size mismatch: ' + fname)
        if _sha256(raw) != entry['sha256']:
            _fail('shard sha256 mismatch: ' + fname)
        shard = strict_json.loads_strict(raw, max_bytes=MAX_SHARD_BYTES)
        if shard.get('v') != 1 or shard.get('sourceId') != entry['sourceId'] or shard.get('fields') != SHARD_FIELDS:
            _fail('invalid shard schema: ' + fname)
        rows = shard.get('rows')
        if not isinstance(rows, list) or len(rows) != entry['count']:
            _fail('shard count mismatch: ' + fname)
        id_idx = SHARD_FIELDS.index('id')
        raw_idx = SHARD_FIELDS.index('rawUrl')
        rev_idx = SHARD_FIELDS.index('reviewStatus')
        st_idx = SHARD_FIELDS.index('status')
        for row in rows:
            if not isinstance(row, list) or len(row) != len(SHARD_FIELDS):
                _fail('malformed shard row in ' + fname)
            mid = row[id_idx]
            if not isinstance(mid, str) or not MODULE_ID_RE.match(mid):
                _fail('invalid module id in %s: %r' % (fname, mid))
            if mid in seen_ids:
                _fail('duplicate module id across shards: ' + mid)
            seen_ids.add(mid)
            if row[rev_idx] != 'approved' or row[st_idx] == 'removed':
                _fail('unapproved or removed module in formal shard: ' + mid)
            if not _is_safe_https_url(row[raw_idx]):
                _fail('invalid rawUrl in formal shard: ' + mid)
        total += len(rows)

    actual_files = {p.name for p in root.glob('catalog-*.json') if p.name not in ('catalog-index.json', 'catalog-audit.json')}
    if actual_files != expected_files:
        _fail('unexpected shard files: ' + ', '.join(sorted(actual_files ^ expected_files)))
    if index_doc['summary']['totalModules'] != total:
        _fail('summary.totalModules mismatch')
    if index_doc['summary']['totalSources'] != len(seen_sources):
        _fail('summary.totalSources mismatch')
    return index_doc


def _load_json(path):
    return strict_json.loads_strict(Path(path).read_bytes(), max_bytes=MAX_JSON_BYTES)


def main(argv=None):
    parser = argparse.ArgumentParser(description='Multi-source module catalog sync and verification')
    sub = parser.add_subparsers(dest='cmd', required=True)

    p_build = sub.add_parser('build', help='Build versioned sharded catalog snapshot')
    p_build.add_argument('--taxonomy', default='contracts/catalog/taxonomy.json')
    p_build.add_argument('--sources', default='contracts/catalog/sources.json')
    p_build.add_argument('--content-store', default=None,
                         help='Private content store root with approved snapshots (optional)')
    p_build.add_argument('--environment', default='production',
                         choices=(content_snapshot.ENVIRONMENTS if content_snapshot else ('staging', 'production')))
    p_build.add_argument('--community-submissions', default=None)
    p_build.add_argument('--previous-dir', default=None)
    p_build.add_argument('--out', required=True)
    p_build.add_argument('--cache-file', default=None)
    p_build.add_argument('--meta-out', default=None,
                         help='Optional JSON output for pure-metadata section hashes and script URLs')
    p_build.add_argument('--workers', type=int, default=12)
    p_build.add_argument('--verbose', action='store_true')
    p_build.add_argument('--token-env', default='GITHUB_TOKEN')

    p_verify = sub.add_parser('verify', help='Verify a catalog snapshot directory')
    p_verify.add_argument('snapshot_dir')

    args = parser.parse_args(argv)
    try:
        if args.cmd == 'verify':
            idx = verify_snapshot(args.snapshot_dir)
            print('verified %s (%d modules across %d sources)' % (
                idx['snapshotVersion'], idx['summary']['totalModules'], idx['summary']['totalSources']))
            return 0
        taxonomy = _load_json(args.taxonomy)
        sources = _load_json(args.sources)
        community = _load_json(args.community_submissions) if args.community_submissions else None
        import os
        token = os.environ.get(args.token_env) if args.token_env else None
        client = GitHubClient(token=token)
        if Path(args.out).exists() and args.previous_dir is None:
            tmp_prev = Path(str(args.out) + '.prev')
            if tmp_prev.exists():
                shutil.rmtree(tmp_prev)
            shutil.copytree(args.out, tmp_prev)
            previous_dir = tmp_prev
        else:
            previous_dir = args.previous_dir
        blob_cache = {}
        if args.cache_file and Path(args.cache_file).is_file():
            blob_cache = _load_json(args.cache_file)
        idx, audit = build_snapshot(
            taxonomy, sources, args.out,
            content_store=args.content_store,
            environment=args.environment,
            community_submissions=community,
            github_client=client,
            previous_dir=previous_dir,
            blob_cache=blob_cache,
            max_workers=max(1, args.workers),
            verbose=args.verbose,
        )
        if args.cache_file:
            cache_path = Path(args.cache_file)
            cache_path.parent.mkdir(parents=True, exist_ok=True)
            cache_path.write_bytes(_canonical_json_bytes(blob_cache, compact=True))
        if args.meta_out and isinstance(blob_cache.get('__meta__'), dict):
            meta_by_id = {}
            all_urls = set()
            for src_bucket in blob_cache['__meta__'].values():
                if not isinstance(src_bucket, dict):
                    continue
                for entry in src_bucket.values():
                    if not isinstance(entry, dict):
                        continue
                    mid = entry.get('id')
                    if mid:
                        meta_by_id[mid] = entry.get('sections') or {}
                    for u in entry.get('scriptUrls') or []:
                        all_urls.add(u)
            meta_path = Path(args.meta_out)
            meta_path.parent.mkdir(parents=True, exist_ok=True)
            meta_path.write_bytes(_canonical_json_bytes({
                'schemaVersion': 1,
                'generatedAt': idx['generatedAt'],
                'sectionsById': meta_by_id,
                'scriptUrls': sorted(all_urls),
            }, compact=True))
        verify_snapshot(args.out)
        print('built %s (%d modules, %d sources, %d unmapped, %d fallbacks)' % (
            idx['snapshotVersion'],
            idx['summary']['totalModules'],
            idx['summary']['totalSources'],
            idx['summary']['unmappedCount'],
            len(audit['fallbackSources']),
        ))
        return 0
    except Exception as exc:
        print('error: ' + str(exc), file=sys.stderr)
        return 1


if __name__ == '__main__':
    raise SystemExit(main())
