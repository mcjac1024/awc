# Report a failed pause

English | [中文](task-pause-failed.zh.md)

Executor → platform. Frame type: `TASK_PAUSE_FAILED`.

Return `dispatchId` and `error` if pausing or saving the checkpoint fails. The platform acknowledges the report with a result receipt.

## Message fields

| Field | JSON type | Condition | Description |
| --- | --- | --- | --- |
| `type` | String |  | Fixed value `TASK_PAUSE_FAILED`. |
| `dispatchId` | Integer |  | ID of this dispatch attempt for the work item. |
| `error` | String | On failure | Description of the failure. |

## Example frame

```json
{
  "type": "TASK_PAUSE_FAILED",
  "dispatchId": 701,
  "error": "Model unavailable"
}
```

## Example reply

See [TASK_RESULT_ACK](task-result-ack.md) for the reply fields.

```json
{
  "type": "TASK_RESULT_ACK",
  "dispatchId": 701,
  "accepted": true
}
```

## Related protocol

- [TASK_RESULT_ACK](task-result-ack.md)
- [TASK_PAUSE](task-pause.md)

Message handling in [InboundFrameRouter.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/InboundFrameRouter.java).
