# 上报模型用量

[English](usage.md) | 中文

向派单的 `usageReportPath` 发送 POST 请求，用执行器令牌认证。托管派单还要在 `X-Autowonder-Execution-Grant` 请求头携带最新执行授权，并在 JSON body 中携带原始 `resultOriginCapsule`。任务取消后仍可补报已经产生的用量。

```http
POST /api/daemon/dispatches/701/usage?token=EXAMPLE HTTP/1.1
X-Autowonder-Execution-Grant: {"fence":{"executorId":"42","workerGeneration":"3","executionEpoch":"9","dispatchId":"701","attempt":"1"},"expiresAt":"2026-12-25T10:00:00Z","credentialRef":"EXAMPLE"}
Content-Type: application/json

{"usage":[{"step_id":"42","provider":"pi","model":"example","input_tokens":120,"output_tokens":38}],"resultOriginCapsule":"EXAMPLE"}
```

每次最多发送 1000 条 `usage`。同一派单下，按步骤 `step_id`、提供方 `provider` 和模型 `model` 上报累计值。输入、输出、缓存读取、缓存写入和推理用量分别填入 `input_tokens`、`output_tokens`、`cache_read_tokens`、`cache_write_tokens` 和 `reasoning_tokens`。积分填入 `credits`。

```json
{"status":"accepted","entries":1}
```

成功时返回 HTTP 200，`entries` 表示记录条数。超过数量限制返回 400，认证失败返回 401。

服务端校验见[DaemonTaskUsageController.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/aiusage/DaemonTaskUsageController.java)。
