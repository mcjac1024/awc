# Human requests during dispatches

English | [中文](dispatch-requests-v1.zh.md)

Heartbeat capability identifier: `DISPATCH_REQUESTS_V1`.

Advertise support for dispatches that require human requests.

## Example declaration

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "DISPATCH_REQUESTS_V1"
  ]
}
```

## Related protocol

- [TASK_DISPATCH](../messages/task-dispatch.md)

Capability implementation in [DispatchService.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/dispatch/DispatchService.java).
