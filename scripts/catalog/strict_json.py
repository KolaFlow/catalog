"""Strict, deterministic JSON helpers for release metadata and manifests."""
import hashlib
import json


class StrictJSONError(ValueError):
    pass


def _pairs(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise StrictJSONError('duplicate JSON key: ' + key)
        result[key] = value
    return result


def _constant(value):
    raise StrictJSONError('invalid JSON constant: ' + value)


def _reject_surrogates(value):
    if isinstance(value, str):
        if any(0xD800 <= ord(ch) <= 0xDFFF for ch in value):
            raise StrictJSONError('invalid Unicode surrogate in string')
    elif isinstance(value, list):
        for item in value:
            _reject_surrogates(item)
    elif isinstance(value, dict):
        for key, item in value.items():
            _reject_surrogates(key)
            _reject_surrogates(item)


def loads_strict(data, max_bytes=None):
    """Decode UTF-8 JSON bytes, rejecting BOM, CRLF, duplicate keys and NaN."""
    if not isinstance(data, (bytes, bytearray)):
        raise StrictJSONError('JSON bytes required')
    if max_bytes is not None and len(data) > max_bytes:
        raise StrictJSONError('JSON document too large')
    try:
        text = bytes(data).decode('utf-8')
    except UnicodeDecodeError as exc:
        raise StrictJSONError('invalid UTF-8') from exc
    if text.startswith('\ufeff'):
        raise StrictJSONError('BOM rejected')
    if '\r' in text:
        raise StrictJSONError('CRLF rejected; LF required')
    try:
        value = json.loads(text, object_pairs_hook=_pairs, parse_constant=_constant)
    except json.JSONDecodeError as exc:
        raise StrictJSONError('invalid JSON: ' + exc.msg) from exc
    _reject_surrogates(value)
    return value


def dumps_canonical(value):
    """Deterministic UTF-8 JSON: sorted keys, LF, trailing newline."""
    try:
        text = json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2, allow_nan=False)
    except (TypeError, ValueError) as exc:
        raise StrictJSONError('cannot serialize JSON: ' + str(exc)) from exc
    return (text + '\n').encode('utf-8')


def sha256_hex(data):
    return hashlib.sha256(data).hexdigest()


def is_hex(value, length):
    return (isinstance(value, str) and len(value) == length
            and all(ch in '0123456789abcdef' for ch in value))
