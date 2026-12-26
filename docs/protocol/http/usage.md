# Report model usage

English | [中文](usage.zh.md)

POST to the dispatch’s `usageReportPath` with the executor token. Managed dispatches also send the latest execution grant in `X-Autowonder-Execution-Grant` and the original `resultOriginCapsule` in the JSON body. You can report usage already incurred after a cancellation.

```http
POST /api/daemon/dispatches/701/usage?token=EXAMPLE HTTP/1.1
X-Autowonder-Execution-Grant: {"fence":{"executorId":"42","workerGeneration":"3","executionEpoch":"9","dispatchId":"701","attempt":"1"},"expiresAt":"2026-12-25T10:00:00Z","credentialRef":"EXAMPLE"}
Content-Type: application/json

{"usage":[{"step_id":"42","provider":"pi","model":"example","input_tokens":120,"output_tokens":38}],"resultOriginCapsule":"EXAMPLE"}
```

Send up to 1,000 entries in `usage`. Report cumulative totals by dispatch, `step_id`, `provider` and `model`. Use `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_write_tokens` and `reasoning_tokens` for token counts and `credits` for credits.

```json
{"status":"accepted","entries":1}
```

HTTP 200 returns the recorded count in `entries`. An oversized batch returns 400 and failed authentication returns 401.

See [DaemonTaskUsageController.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/aiusage/DaemonTaskUsageController.java).
