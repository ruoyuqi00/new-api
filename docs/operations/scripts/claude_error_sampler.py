"""Read-only, half-hour Claude error sampling for the production MySQL host.

No request bodies, successful response bodies, API keys, or paid probes are collected.
This observes retained errors; it is not a response interceptor or model verifier.
"""
import argparse
import collections
import datetime
import hashlib
import json
import os
import pathlib
import re
import subprocess
import threading
import time


REQUEST_ID = re.compile(r'\|\s*([A-Za-z0-9]{25,64})\s*\|')
CHANNEL_ERROR = re.compile(r'channel error \(channel #(\d+), status code: (\d+)\): (.*)')
SQL_COMMAND = ['docker', 'exec', '-i', 'newapi-mysql', 'sh', '-lc',
               'MYSQL_PWD="$MYSQL_PASSWORD" mysql --default-character-set=utf8mb4 -N -B --raw -u"$MYSQL_USER" "$MYSQL_DATABASE"']


def stamp(epoch):
    return datetime.datetime.fromtimestamp(epoch, datetime.timezone.utc).isoformat()


def safe_text(value):
    text = str(value or '')
    text = re.sub(r'(?i)\bBearer\s+\S+', 'Bearer [redacted]', text)
    text = re.sub(r'\b(?:sk|sess|key)-[A-Za-z0-9_-]{8,}', '[redacted]', text)
    text = re.sub(r'(?i)(api[_-]?key|access[_-]?token|authorization|password)(["\s:=]+)[^\s,;}]+',
                  r'\1\2[redacted]', text)
    text = re.sub(r'https?://[^\s<>"\x27]+', '[url redacted]', text)
    text = re.sub(r'\b[^\s@]+@[^\s@]+\.[^\s@]+\b', '[email redacted]', text)
    return text[:1200]


def error_fields(message, other):
    error_type = other.get('error_type')
    error_code = other.get('error_code')
    text = message or ''
    # Error bodies may have a trailing gateway status suffix. Keep only error
    # fields from JSON, never request/messages/content or arbitrary nested data.
    if '{' in text:
        try:
            root, _ = json.JSONDecoder().raw_decode(text[text.index('{'):])
            body = root.get('error', root) if isinstance(root, dict) else {}
            text = 'structured error without scalar message'
            if isinstance(body, dict):
                if isinstance(body.get('message'), str):
                    text = body['message']
                error_type = body.get('type', error_type)
                error_code = body.get('code', error_code)
        except (ValueError, TypeError):
            text = 'unparseable structured error (body omitted)'
    if not isinstance(error_type, (str, int, float, bool)):
        error_type = None
    if not isinstance(error_code, (str, int, float, bool)):
        error_code = None
    return {'message': safe_text(text), 'error_type': safe_text(error_type) or None,
            'error_code': safe_text(error_code) or None}


def category(message, status):
    text = message.lower()
    for name, terms in [
        ('no_available_token', ['无可用token', '无可用 token', 'no available token', 'no available account']),
        ('overloaded', ['overloaded', 'overload', '过载']),
        ('rate_limit', ['rate limit', 'rate_limit', 'too many requests', '限流']),
        ('authentication', ['authentication', 'unauthorized', 'invalid api key', '认证失败']),
        ('forbidden', ['forbidden', 'access denied', '所属分组已删除']),
        ('context_length', ['context length', 'context_length', 'prompt is too long']),
        ('timeout', ['timeout', 'timed out', 'request exceeded', '超时']),
        ('upstream_unavailable', ['temporarily unavailable', 'service unavailable', '稍后重试', '服务不可用']),
    ]:
        if any(term in text for term in terms):
            return name
    return {429: 'rate_limit', 401: 'authentication', 403: 'forbidden',
            400: 'bad_request', 502: 'upstream_unavailable',
            503: 'upstream_unavailable', 504: 'timeout'}.get(status, 'unclassified')


def build_report(rows, channels, lines, start, until):
    scoped = {x['id']: x for x in channels
              if x['type'] == 14 or 'claude' in x.get('models', '').lower()}
    scoped_groups = {g for x in scoped.values() for g in x.get('groups', '').split(',') if g}
    totals = dict.fromkeys(['claude_consumed', 'scoped_consumed', 'other_or_unclassified_consumed',
                           'claude_stream_errors', 'claude_client_disconnects',
                           'database_error_rows', 'stream_errors',
                           'client_disconnects', 'channel_error_attempts',
                           'model_label_anomalies', 'timeout_tags_removed', 'provider_metadata_rejections',
                           'provider_metadata_fields_removed',
                           'invalid_other_json'], 0)
    requests, parsed_rows, groups, alerts = {}, [], {}, []
    for original in rows:
        row = dict(original)
        if not ('claude' in row.get('model_name', '').lower() or
                'claude' in (row.get('actual_response_model') or '').lower() or
                row.get('channel_id') in scoped or row.get('group') in scoped_groups):
            continue
        try:
            other = row.get('other') or {}
            row['other'] = json.loads(other) if isinstance(other, str) else other
            if not isinstance(row['other'], dict):
                raise ValueError('other is not an object')
        except ValueError:
            totals['invalid_other_json'] += 1
            row['other'] = {}
        parsed_rows.append(row)
        rid = row.get('request_id')
        # Consumption is the final selected channel; do not replace it with a
        # failed retry if error logging is enabled at a later date.
        if rid and (rid not in requests or row.get('type') == 2):
            requests[rid] = row
        group = row.get('group') or '(unknown)'
        metrics = groups.setdefault(group, collections.Counter())
        if row.get('type') != 2:
            totals['database_error_rows'] += 1
            continue
        is_claude = ('claude' in row.get('model_name', '').lower() or
                     'claude' in (row.get('actual_response_model') or '').lower())
        totals['scoped_consumed'] += 1
        totals['claude_consumed' if is_claude else 'other_or_unclassified_consumed'] += 1
        metrics['consumed'] += 1
        metrics['claude_consumed' if is_claude else 'other_or_unclassified_consumed'] += 1
        stream = row['other'].get('stream_status') or {}
        if stream.get('status') == 'error':
            key = 'client_disconnects' if stream.get('end_reason') == 'client_gone' else 'stream_errors'
            totals[key] += 1
            if is_claude:
                totals['claude_' + key] += 1
            metrics[key] += 1
        actual = row.get('actual_response_model') or ''
        if ('claude' in row.get('model_name', '').lower() and actual and
                ('claude' not in actual.lower() or any(name in actual.lower() for name in ['kiro', 'deepseek']))):
            totals['model_label_anomalies'] += 1
            alerts.append({'kind': 'model_label_anomaly', 'request_id': rid,
                           'requested_model': row['model_name'], 'declared_response_model': safe_text(actual),
                           'group': group, 'channel_id': row.get('channel_id')})

    http, events, stream_messages, filtered, rejected, cleaned = {}, [], {}, set(), set(), set()
    seen = set()
    for line in lines:
        match = REQUEST_ID.search(line)
        if not match:
            continue
        rid = match[1]
        if 'removed private provider extension fields from Claude response metadata' in line:
            channel = re.search(r'channel #(\d+)', line)
            if rid not in cleaned and (rid in requests or (channel and int(channel[1]) in scoped)):
                cleaned.add(rid)
                alerts.append({'kind': 'provider_metadata_fields_removed', 'request_id': rid,
                               'channel_id': int(channel[1]) if channel else None})
            continue
        if 'blocked private provider identifier in Claude response metadata' in line:
            channel = re.search(r'channel #(\d+)', line)
            if rid not in rejected and (rid in requests or (channel and int(channel[1]) in scoped)):
                rejected.add(rid)
                alerts.append({'kind': 'provider_metadata_rejected', 'request_id': rid,
                               'channel_id': int(channel[1]) if channel else None})
            continue
        cooldown = re.search(r'channel pool cooldown set: channel #(\d+) group=(.*?) model=(.*?) seconds=', line)
        if cooldown and int(cooldown[1]) in scoped:
            metadata = requests.setdefault(rid, {'other': {}})
            metadata.setdefault('model_name', safe_text(cooldown[3]))
            metadata.setdefault('group', safe_text(cooldown[2]))
            continue
        if '[GIN]' in line:
            fields = line.split('|')
            if len(fields) > 3 and fields[3].strip().isdigit():
                http[rid] = int(fields[3].strip())
            continue
        error = CHANNEL_ERROR.search(line)
        if error:
            channel, status, message = int(error[1]), int(error[2]), error[3].strip()
            if channel not in scoped and rid not in requests:
                continue
            # Docker's nanosecond timestamp preserves repeated attempts with
            # identical errors. Only an identical log occurrence is deduped.
            key = line.strip()
            if key not in seen:
                seen.add(key)
                events.append({'request_id': rid, 'channel_id': channel,
                               'recorded_error_status': status, 'message': message,
                               'source': 'channel_error_log'})
            continue
        if 'stream ended:' in line and '[ERR]' in line:
            summary = line.split('stream ended:', 1)[1].strip()
            if 'end_error=' in summary:
                try:
                    summary, _ = json.JSONDecoder().raw_decode(summary.split('end_error=', 1)[1])
                except ValueError:
                    summary = 'unparseable structured error (body omitted)'
            stream_messages[rid] = summary
        if 'removed model tag from upstream timeout notice' in line:
            channel = re.search(r'channel #(\d+)', line)
            if rid not in filtered and (rid in requests or (channel and int(channel[1]) in scoped)):
                filtered.add(rid)
                alerts.append({'kind': 'timeout_tag_filtered', 'request_id': rid,
                               'channel_id': int(channel[1]) if channel else None})
    totals['channel_error_attempts'] = len(events)
    totals['timeout_tags_removed'] = len(filtered)
    totals['provider_metadata_rejections'] = len(rejected)
    totals['provider_metadata_fields_removed'] = len(cleaned)
    represented = {(e['request_id'], e['channel_id']) for e in events}
    for row in parsed_rows:
        rid, channel = row.get('request_id'), row.get('channel_id')
        if row.get('type') == 5 and (rid, channel) not in represented:
            events.append({'request_id': rid, 'channel_id': channel,
                           'recorded_error_status': row['other'].get('status_code'),
                           'message': row.get('content') or '', 'source': 'database_error'})
        stream = row['other'].get('stream_status') or {}
        if (row.get('type') != 2 or stream.get('status') != 'error' or
                stream.get('end_reason') == 'client_gone'):
            continue
        terminal_message = stream_messages.get(rid) or stream.get('end_error') or '; '.join(stream.get('errors') or [])
        matching_attempt = [e for e in events if e['request_id'] == rid and e['channel_id'] == channel]
        same_terminal_error = matching_attempt and (not terminal_message or any(
            error_fields(e['message'], {})['message'] == error_fields(terminal_message, {})['message']
            for e in matching_attempt))
        if (row.get('type') == 2 and stream.get('status') == 'error' and
                stream.get('end_reason') != 'client_gone' and not same_terminal_error):
            events.append({'request_id': rid, 'channel_id': channel,
                           'recorded_error_status': None, 'source': 'stream_status',
                           'message': terminal_message or 'stream incomplete: ' + stream.get('end_reason', 'unknown')})
    buckets = {}
    for event in events:
        row = requests.get(event['request_id'], {})
        fields = error_fields(event.pop('message'), row.get('other') or {})
        event.update(fields)
        event.update({'model': row.get('model_name'), 'group': row.get('group'),
                      'channel_name': scoped.get(event['channel_id'], {}).get('name'),
                      'registered_channel_groups': scoped.get(event['channel_id'], {}).get('groups', '').split(','),
                      'scope': ('claude_model' if ('claude' in row.get('model_name', '').lower() or
                                                  'claude' in (row.get('actual_response_model') or '').lower()) else
                                'related_group' if row.get('actual_response_model') else
                                'claude_capable_channel_unclassified' if event['channel_id'] in scoped else 'related_group'),
                      'client_http_status': http.get(event['request_id']),
                      'declared_response_model': row.get('actual_response_model'),
                      'stream_status': {k: row.get('other', {}).get('stream_status', {}).get(k)
                                        for k in ['status', 'end_reason', 'error_count']},
                      'usage_source': row.get('other', {}).get('usage_source')})
        kind = category(event['message'], event['recorded_error_status'])
        if kind == 'unclassified' and event['source'] == 'stream_status':
            kind = 'stream_incomplete'
        event['category'] = kind
        if event['scope'] != 'related_group' and re.search(r'(?i)\[(?:kiro|deepseek|gpt|gemini|qwen|kimi)[^\]]*\]', fields['message']):
            alerts.append({'kind': 'foreign_model_tag_in_error', 'request_id': event['request_id'],
                           'channel_id': event['channel_id']})
        normalized = re.sub(r'(?i)(request id:|req_)[A-Za-z0-9_ -]+', r'\1[id]', fields['message'])
        signature = hashlib.sha256(json.dumps([kind, event['recorded_error_status'],
            fields['error_type'], fields['error_code'], normalized], ensure_ascii=False).encode()).hexdigest()[:20]
        bucket = buckets.setdefault(signature, {'signature': signature, 'category': kind,
                    'count': 0, 'samples': [], 'groups': set(), 'channels': set()})
        bucket['count'] += 1
        bucket['groups'].add(event['group'] or '(unknown)')
        if event['channel_id'] is not None:
            bucket['channels'].add(event['channel_id'])
        if len(bucket['samples']) < 3:
            bucket['samples'].append(event)
        groups.setdefault(event['group'] or '(unknown)', collections.Counter())['error_events'] += 1
    for bucket in buckets.values():
        bucket['groups'] = sorted(bucket['groups'])
        bucket['channels'] = sorted(bucket['channels'])
    return {'schema_version': 1, 'window_start': stamp(start), 'window_end': stamp(until),
            'generated_at': stamp(time.time()), 'passive': True, 'paid_probes': 0,
            'inventory': {'claude_channels': len(scoped),
                          'enabled': sum(x['status'] == 1 for x in scoped.values()),
                          'groups': sorted(scoped_groups)},
            'totals': totals, 'groups': [{'group': name, **dict(value)} for name, value in sorted(groups.items())],
            'errors': sorted(buckets.values(), key=lambda b: (-b['count'], b['signature'])),
            'alerts': alerts,
            'coverage': {'successful_assistant_text_inspected': False, 'raw_response_bodies_saved': False,
                         'model_identity_verified': False,
                         'status_note': 'recorded_error_status is the gateway-adapted error status; client_http_status may be 200 for failed SSE',
                         'unassociated_error_events': sum(not requests.get(e['request_id']) for e in events),
                         'error_fields_note': 'Error type/code are null when retained logs contain only error text; no original error JSON is reconstructed.'}}


def sql_rows(statement):
    result = subprocess.run(SQL_COMMAND, input='SET SESSION MAX_EXECUTION_TIME=5000; '
                            'SET SESSION TRANSACTION READ ONLY;\n' + statement,
                            capture_output=True, text=True, timeout=25)
    if result.returncode:
        # CLI stderr can contain infrastructure details. Keep it on the host,
        # excluding credentials; do not mark an unsuccessful scan as healthy.
        raise RuntimeError('read-only database query failed: ' + safe_text(result.stderr))
    return [json.loads(line) for line in result.stdout.splitlines() if line]


def log_lines(containers, start, until, coverage):
    for name in containers:
        # Docker may apply --tail before --since/--until, silently dropping old
        # lines even when fewer than tail-count lines are returned. Bound the
        # time window and the stream we actually read instead.
        process = subprocess.Popen(['docker', 'logs', '--timestamps', '--since', stamp(start),
                                    '--until', stamp(until), name], stdout=subprocess.PIPE,
                                   stderr=subprocess.STDOUT, text=True, errors='replace')
        watchdog = threading.Timer(90, process.kill)
        watchdog.start()
        count, capped = 0, False
        try:
            for line in process.stdout:
                count += 1
                if count > 250000:
                    capped = True
                    process.kill()
                    break
                if ('[GIN]' in line or '[ERR]' in line or 'channel pool cooldown set:' in line or
                        'blocked private provider identifier in Claude response metadata' in line or
                        'removed private provider extension fields from Claude response metadata' in line or
                        'removed model tag from upstream timeout notice' in line):
                    yield line.rstrip()
            if process.wait(timeout=5) and not capped:
                raise RuntimeError('docker log scan failed for ' + name)
        finally:
            watchdog.cancel()
            process.stdout.close()
            if process.poll() is None:
                process.kill()
                process.wait(timeout=5)
        coverage['log_windows_at_limit'] += int(capped)
        coverage['log_lines_scanned'] += count


def atomic_json(path, value):
    temporary = path.with_suffix('.tmp')
    temporary.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    temporary.replace(path)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output-dir', type=pathlib.Path, required=True)
    parser.add_argument('--until', type=int, help='exclusive window end, Unix seconds')
    args = parser.parse_args()
    output = args.output_dir
    output.mkdir(parents=True, exist_ok=True, mode=0o700)
    until = args.until or int(time.time() // 1800 * 1800)
    start = until - 1800
    channels = sql_rows("SELECT JSON_OBJECT('id',id,'name',name,'type',type,'status',status,"
                        "'groups',`group`,'models',models) FROM channels WHERE type=14 OR LOWER(models) LIKE '%claude%';")
    ids = ','.join(str(int(c['id'])) for c in channels) or '0'
    groups = sorted({g for c in channels for g in c.get('groups', '').split(',') if g})
    # This host's logs.group uses utf8mb4_unicode_ci. Explicit collation keeps
    # CONVERT literals compatible even when the CLI connection default differs.
    # Hex literals also avoid depending on the SQL string escaping mode.
    group_sql = ','.join('CONVERT(0x' + g.encode().hex() + ' USING utf8mb4) COLLATE utf8mb4_unicode_ci'
                         for g in groups) or "''"
    rows = sql_rows("SELECT JSON_OBJECT('id',id,'created_at',created_at,'type',type,'channel_id',channel_id,"
                    "'model_name',model_name,'actual_response_model',actual_response_model,'group',`group`,"
                    "'request_id',request_id,'upstream_request_id',upstream_request_id,"
                    "'content',IF(type=5,LEFT(content,8192),''),'other',other) FROM logs "
                    f"WHERE created_at>={start} AND created_at<{until} AND type IN (2,5) "
                    f"AND (LOWER(model_name) LIKE '%claude%' OR LOWER(actual_response_model) LIKE '%claude%' "
                    f"OR channel_id IN ({ids}) OR `group` IN ({group_sql})) "
                    "ORDER BY created_at,id LIMIT 20001;")
    result = subprocess.run(['docker', 'ps', '-a', '--format', '{{.Names}}'],
                            capture_output=True, text=True, timeout=10, check=True)
    names = [n for n in result.stdout.splitlines() if n.startswith(('yuapi-production-', 'yuapi-claude-'))]
    inspected = subprocess.run(['docker', 'inspect', *names], capture_output=True, text=True, timeout=10, check=True)
    containers = []
    for app in json.loads(inspected.stdout):
        state = app['State']
        created = datetime.datetime.fromisoformat(app['Created'].replace('Z', '+00:00')).timestamp()
        finished = state.get('FinishedAt', '')
        if created >= until:
            continue
        if not state['Running'] and finished and not finished.startswith('0001-'):
            if datetime.datetime.fromisoformat(finished.replace('Z', '+00:00')).timestamp() < start:
                continue
        containers.append(app['Name'].lstrip('/'))
    if not containers:
        raise RuntimeError('no production gateway container found')
    coverage = {'log_windows_at_limit': 0, 'log_lines_scanned': 0,
                'historical_log_retention_verified': False,
                'database_row_limit_reached': len(rows) > 20000, 'containers': containers}
    report = build_report(rows[:20000], channels, log_lines(containers, start, until, coverage), start, until)
    report['coverage'].update(coverage)
    previous_path = output / 'state.json'
    previous = json.loads(previous_path.read_text()) if previous_path.exists() else {}
    known = set(previous.get('known_signatures', []))
    for error in report['errors']:
        if error['signature'] not in known:
            report['alerts'].append({'kind': 'new_error_signature', 'signature': error['signature'],
                                     'category': error['category'], 'count': error['count']})
    last = previous.get('window_end_epoch')
    if last and last < start:
        report['alerts'].append({'kind': 'observation_gap', 'start': stamp(last), 'end': stamp(start)})
    complete = not (coverage['database_row_limit_reached'] or coverage['log_windows_at_limit'] or
                    report['totals']['invalid_other_json'])
    report['coverage']['retained_log_scan_complete'] = complete
    if not complete:
        report['alerts'].append({'kind': 'incomplete_capture'})
    name = datetime.datetime.fromtimestamp(until, datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
    atomic_json(output / ('sample-' + name + '.json'), report)
    atomic_json(output / 'latest.json', report)
    if report['alerts']:
        atomic_json(output / 'latest-actionable.json', report)
        print(json.dumps({'actionable': True, 'window_end': report['window_end'],
                          'alerts': report['alerts'], 'report': str(output / 'latest.json')}, ensure_ascii=False))
    else:
        print(json.dumps({'actionable': False, 'window_end': report['window_end'], 'totals': report['totals']}))
    atomic_json(previous_path, {'window_end_epoch': until,
                'known_signatures': sorted(known | {e['signature'] for e in report['errors']})})
    # Only generated sampler history is rotated; no application logs are touched.
    for path in output.glob('sample-????????T??????Z.json'):
        if path.stat().st_mtime < time.time() - 14 * 86400:
            path.unlink()


if __name__ == '__main__':
    main()
