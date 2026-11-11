import io
import json
import unittest
from unittest import mock

from claude_error_sampler import build_report, log_lines


RID = '202611100331166170514948268d9d6DZgkYtys'
CHANNELS = [{'id': 14, 'name': 'pool', 'type': 14, 'status': 1,
             'groups': 'custom-pool', 'models': 'claude-opus-5-5'}]


def usage(**changes):
    row = {'id': 1, 'created_at': 100, 'type': 2, 'channel_id': 14,
           'model_name': 'claude-opus-5-5', 'actual_response_model': 'claude-opus-5-5',
           'group': 'custom-pool', 'request_id': RID, 'other': '{}'}
    row.update(changes)
    return row


class ClaudeErrorSamplerTests(unittest.TestCase):
    def test_stream_error_is_counted_despite_http_200_and_duplicate_log_lines(self):
        row = usage(other=json.dumps({'stream_status': {
            'status': 'error', 'end_reason': 'handler_stop', 'error_count': 1}}))
        error = f'[ERR] date | {RID} | channel error (channel #14, status code: 500): Service Overloaded'
        report = build_report([row], CHANNELS, [error, error,
            f'[ERR] date | {RID} | stream ended: reason=handler_stop end_error="Service Overloaded" soft_errors=1',
            f'[GIN] date | relay | {RID} | 200 | 1s | 127.0.0.1 | POST /v1/messages'], 0, 1800)
        self.assertEqual(report['totals']['claude_consumed'], 1)
        self.assertEqual(report['totals']['stream_errors'], 1)
        self.assertEqual(report['totals']['channel_error_attempts'], 1)
        sample = report['errors'][0]['samples'][0]
        self.assertEqual(sample['client_http_status'], 200)
        self.assertEqual(sample['recorded_error_status'], 500)
        self.assertEqual(sample['category'], 'overloaded')

    def test_custom_group_is_in_scope_and_unrelated_model_is_excluded(self):
        rows = [usage(model_name='custom-alias', actual_response_model=''),
                usage(id=2, channel_id=99, group='other', model_name='deepseek-v4.1-flash',
                      actual_response_model='deepseek-v4.1-flash')]
        report = build_report(rows, CHANNELS, [], 0, 1800)
        self.assertEqual(report['totals']['scoped_consumed'], 1)
        self.assertEqual(report['totals']['claude_consumed'], 0)
        self.assertEqual(report['groups'][0]['group'], 'custom-pool')
        self.assertFalse(report['coverage']['successful_assistant_text_inspected'])

    def test_error_json_keeps_error_fields_and_redacts_credentials(self):
        body = json.dumps({'type': 'error', 'error': {'type': 'rate_limit_error',
            'code': 'quota_exceeded', 'message': 'rate limit Bearer private-secret sk-abcdefghijklmnop'},
            'request': {'messages': [{'content': 'private prompt'}]}})
        row = usage(type=5, content=body,
                    other=json.dumps({'status_code': 429, 'error_type': 'claude_error'}))
        report = build_report([row], CHANNELS, [], 0, 1800)
        sample = report['errors'][0]['samples'][0]
        self.assertEqual(sample['error_type'], 'rate_limit_error')
        self.assertEqual(sample['error_code'], 'quota_exceeded')
        self.assertEqual(sample['category'], 'rate_limit')
        output = json.dumps(report)
        for secret in ['private-secret', 'sk-abcdefghijklmnop', 'private prompt']:
            self.assertNotIn(secret, output)

    def test_model_mismatch_and_removed_notice_are_explicit_alerts(self):
        line = f'[WARN] date | {RID} | removed model tag from upstream timeout notice (channel #14, model claude-opus-5-5): "[req_test] [deepseek-v4.1-flash]"'
        report = build_report([usage(actual_response_model='deepseek-v4.1-flash')],
                              CHANNELS, [line], 0, 1800)
        self.assertEqual(report['totals']['model_label_anomalies'], 1)
        self.assertEqual(report['totals']['timeout_tags_removed'], 1)
        self.assertEqual({x['kind'] for x in report['alerts']},
                         {'model_label_anomaly', 'timeout_tag_filtered'})

    def test_client_disconnects_do_not_become_upstream_failures(self):
        row = usage(other=json.dumps({'stream_status': {
            'status': 'error', 'end_reason': 'client_gone'}}))
        report = build_report([row], CHANNELS, [], 0, 1800)
        self.assertEqual(report['totals']['client_disconnects'], 1)
        self.assertEqual(report['totals']['stream_errors'], 0)
        self.assertEqual(report['errors'], [])

    def test_stream_error_without_channel_log_is_retained(self):
        row = usage(other=json.dumps({'stream_status': {
            'status': 'error', 'end_reason': 'handler_stop'}}))
        report = build_report([row], CHANNELS, [], 0, 1800)
        self.assertEqual(report['errors'][0]['category'], 'stream_incomplete')
        self.assertIsNone(report['errors'][0]['samples'][0]['recorded_error_status'])

    def test_truncated_json_and_nested_error_fields_cannot_copy_request_content(self):
        for body in ['{"error":{"message":"bad request"},"request":{"messages":["PRIVATE_PROMPT"',
                     json.dumps({'error': {'message': {'messages': ['PRIVATE_PROMPT']},
                                          'code': {'prompt': 'PRIVATE_PROMPT'}}})]:
            report = build_report([usage(type=5, content=body)], CHANNELS, [], 0, 1800)
            self.assertNotIn('PRIVATE_PROMPT', json.dumps(report))

    def test_retry_error_does_not_hide_final_stream_error(self):
        row = usage(channel_id=15, other=json.dumps({'stream_status': {
            'status': 'error', 'end_reason': 'handler_stop'}}))
        channels = CHANNELS + [dict(CHANNELS[0], id=15)]
        lines = [f'[ERR] date | {RID} | channel error (channel #14, status code: 503): Service Overloaded',
                 f'[ERR] date | {RID} | stream ended: reason=handler_stop end_error="Request timed out" soft_errors=1']
        report = build_report([row], channels, lines, 0, 1800)
        self.assertEqual({e['category'] for e in report['errors']}, {'overloaded', 'timeout'})

    def test_distinct_log_occurrences_are_not_merged_into_one_attempt(self):
        lines = [f'[ERR] date-{i} | {RID} | channel error (channel #14, status code: 503): Service Overloaded'
                 for i in range(2)]
        report = build_report([usage()], CHANNELS, lines, 0, 1800)
        self.assertEqual(report['totals']['channel_error_attempts'], 2)

    def test_mixed_groups_do_not_inflate_claude_request_counts(self):
        rows = [usage(), usage(id=2, channel_id=99, request_id=RID+'x',
                              model_name='deepseek-v4.1-flash', actual_response_model='deepseek-v4.1-flash')]
        report = build_report(rows, CHANNELS, [], 0, 1800)
        self.assertEqual(report['totals']['scoped_consumed'], 2)
        self.assertEqual(report['totals']['claude_consumed'], 1)

    def test_cooldown_metadata_identifies_failed_request_without_usage_row(self):
        lines = [f'[ERR] date | {RID} | channel error (channel #14, status code: 502): temporarily unavailable',
                 f'[WARN] date | {RID} | channel pool cooldown set: channel #14 group=custom-pool model=claude-opus-5-5 seconds=10 reason=status=502']
        report = build_report([], CHANNELS, lines, 0, 1800)
        self.assertEqual(report['errors'][0]['samples'][0]['group'], 'custom-pool')

    def test_generic_mixed_provider_channel_does_not_make_gpt_a_claude_request(self):
        channels = [dict(CHANNELS[0], type=1, models='claude-opus-5-5,gpt-5')]
        report = build_report([usage(model_name='gpt-5', actual_response_model='gpt-5')], channels, [], 0, 1800)
        self.assertEqual(report['totals']['claude_consumed'], 0)
        self.assertEqual(report['totals']['scoped_consumed'], 1)

    def test_response_declaring_claude_on_unlisted_alias_is_in_scope(self):
        report = build_report([usage(channel_id=99, group='other', model_name='pool-alias')], CHANNELS, [], 0, 1800)
        self.assertEqual(report['totals']['claude_consumed'], 1)

    def test_kiro_claude_alias_and_metadata_rejection_are_reported(self):
        line = f'[WARN] date | {RID} | blocked private provider identifier in Claude response metadata (channel #14, field="$.model", original_model="kiro-claude-opus-5-5")'
        report = build_report([usage(actual_response_model='kiro-claude-opus-5-5')], CHANNELS, [line], 0, 1800)
        self.assertEqual(report['totals']['model_label_anomalies'], 1)
        self.assertEqual(report['totals']['provider_metadata_rejections'], 1)
        self.assertIn('provider_metadata_rejected', {a['kind'] for a in report['alerts']})

    def test_removed_provider_fields_are_not_request_failures(self):
        line = f'[WARN] date | {RID} | removed private provider extension fields from Claude response metadata (channel #14, fields=["$.kiro_thinking"])'
        process = mock.Mock(stdout=io.StringIO(line + '\n' + line + '\n'))
        process.wait.return_value = 0
        process.poll.return_value = 0
        coverage = {'log_windows_at_limit': 0, 'log_lines_scanned': 0}
        with mock.patch('claude_error_sampler.subprocess.Popen', return_value=process):
            report = build_report([usage()], CHANNELS, log_lines(['gateway'], 0, 1800, coverage), 0, 1800)
        self.assertEqual(report['totals']['provider_metadata_fields_removed'], 1)
        self.assertEqual(report['totals']['provider_metadata_rejections'], 0)
        self.assertEqual(report['totals']['stream_errors'], 0)
        self.assertEqual(report['errors'], [])
        self.assertIn('provider_metadata_fields_removed', {a['kind'] for a in report['alerts']})


if __name__ == '__main__':
    unittest.main()
