# 重新认领派单

[English](recovery-claim.md) | 中文

`POST /api/daemon/dispatches/{dispatchId}/recovery-claim`

执行器恢复后，用原 dispatchId 认领仍在执行的派单。可认领状态为 DISPATCHED、ACKED 和 RUNNING。

## 请求参数

| 参数 | 位置 | 类型 | 必填 | 描述 |
| --- | --- | --- | --- | --- |
| `dispatchId` | path | 整数 | 是 | 本次派单 ID，同一工单重新派发时可能不同。 |
| `token` | query | 字符串 | 是 | 该派单执行器的连接令牌。 |
| `grant` | JSON body | 对象 | 托管派单时 | 同一派单和执行者的当前执行授权。 |
| `X-Autowonder-Execution-Grant` | Header | JSON 对象 | 托管派单时 | 与 body 中完全相同的授权快照。 |

## 请求示例

旧版执行器省略 body。托管执行器在 body 和请求头中发送同一份当前 grant：

```json
{"grant":{"fence":{"executorId":"42","workerGeneration":"3","executionEpoch":"9","dispatchId":"701","attempt":"1"},"expiresAt":"2026-12-25T10:00:00Z","credentialRef":"EXAMPLE"}}
```

`X-Autowonder-Execution-Grant` 请求头直接放这份紧凑 JSON 对象，不带外层 `grant`。执行器连接令牌仍放在原有 `token` 查询参数中。

## 响应参数

| 字段 | JSON 类型 | 描述 |
| --- | --- | --- |
| `allowed` | 布尔值 | 平台允许当前执行器继续执行该派单。 |
| `status` | 字符串 | 派单当前状态。 |
| `environmentVariables` | 对象 | 本次执行的环境变量名与字符串值。 |
| `executionGrant` | 对象 | 托管派单时 | 同一执行者与栅栏续租后的授权。 |
| `resultOriginCapsule` | 字符串 | 托管派单时 | 随派单保存的原始结果来源凭证。 |

## 成功响应

```json
{
  "allowed": true,
  "status": "RUNNING",
  "environmentVariables": {
    "LANG": "C.UTF-8"
  },
  "executionGrant": {
    "fence": {"executorId":"42","workerGeneration":"3","executionEpoch":"9","dispatchId":"701","attempt":"1"},
    "expiresAt": "2026-12-25T10:01:00Z",
    "credentialRef": "EXAMPLE"
  },
  "resultOriginCapsule": "EXAMPLE"
}
```

HTTP 404 表示派单不存在，409 表示当前状态不允许认领，401 表示认证或写入权限校验失败。托管请求被拒绝后不要继续用过期 grant 写入。成功响应续租原执行者，不会创建新尝试。

## 相关源码

处理请求并生成响应。 [DaemonRecoveryClaimController.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/dispatch/DaemonRecoveryClaimController.java)
