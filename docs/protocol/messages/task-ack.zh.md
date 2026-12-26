# 确认接单

[English](task-ack.md) | 中文

执行器 → 平台。帧类型为 `TASK_ACK`。

接单后回传原派单的 `dispatchId`。托管派单还要回传当前 `executionGrant` 和原始 `resultOriginCapsule`，无论凭证来自 `TASK_DISPATCH` 还是按准备阶段的 fence 领取。任务进度和最终结果随后单独上报。

## 消息参数

| 字段 | JSON 类型 | 描述 |
| --- | --- | --- |
| `type` | 字符串 | 固定为 `TASK_ACK`。 |
| `dispatchId` | 整数 | 本次派单 ID，同一工单重新派发时可能不同。 |
| `executionGrant` | 对象 | 托管派单时 | 平台签发的当前执行授权。 |
| `resultOriginCapsule` | 字符串 | 托管派单时 | 本次派单的原始结果来源凭证。 |

## 消息示例

```json
{
  "type": "TASK_ACK",
  "dispatchId": 701
}
```

1.4.1 未为此消息定义单独的 WebSocket 回执。

## 相关协议

- [TASK_DISPATCH](task-dispatch.zh.md)

消息处理见[InboundFrameRouter.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/InboundFrameRouter.java)。
