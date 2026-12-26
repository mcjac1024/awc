# Report a busy executor

English | [中文](task-busy.zh.md)

Executor → platform. Frame type: `TASK_BUSY`.

Return `dispatchId` when unable to accept the dispatch. The optional `reason` describes why. If a managed dispatch was received, echo its `executionGrant` and `resultOriginCapsule`.

## Message fields

| Field | JSON type | Description |
| --- | --- | --- |
| `type` | String | Fixed value `TASK_BUSY`. |
| `dispatchId` | Integer | ID of this dispatch attempt for the work item. |
| `reason` | String | Reason the executor cannot accept this dispatch. |
| `executionGrant` | Object | Managed dispatch | Current platform-issued execution authority. |
| `resultOriginCapsule` | String | Managed dispatch | Original result-origin proof for this dispatch. |

## Example frame

```json
{
  "type": "TASK_BUSY",
  "dispatchId": 701,
  "reason": "capacity reached"
}
```

Version 1.4.1 defines no dedicated WebSocket receipt for this message.

## Related protocol

- [TASK_DISPATCH](task-dispatch.md)

Message handling in [InboundFrameRouter.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/InboundFrameRouter.java).
