# Accept a dispatch

English | [中文](task-ack.zh.md)

Executor → platform. Frame type: `TASK_ACK`.

Echo the original `dispatchId` after accepting a dispatch. For managed dispatches, also echo the current `executionGrant` and original `resultOriginCapsule`, whether they arrived in `TASK_DISPATCH` or were obtained with the prepared fence. Report progress and the final result separately.

## Message fields

| Field | JSON type | Description |
| --- | --- | --- |
| `type` | String | Fixed value `TASK_ACK`. |
| `dispatchId` | Integer | ID of this dispatch attempt for the work item. |
| `executionGrant` | Object | Managed dispatch | Current platform-issued execution authority. |
| `resultOriginCapsule` | String | Managed dispatch | Original result-origin proof for this dispatch. |

## Example frame

```json
{
  "type": "TASK_ACK",
  "dispatchId": 701
}
```

Version 1.4.1 defines no dedicated WebSocket receipt for this message.

## Related protocol

- [TASK_DISPATCH](task-dispatch.md)

Message handling in [InboundFrameRouter.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/InboundFrameRouter.java).
