# Lightweight checkpoint recovery

English | [中文](checkpoint-lightweight-v1.zh.md)

Heartbeat capability identifier: `CHECKPOINT_LIGHTWEIGHT_V1`.

Advertise support for reading lightweight checkpoints on resume.

## Example declaration

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "CHECKPOINT_LIGHTWEIGHT_V1"
  ]
}
```

## Related protocol

- [Pause and recovery](../tasks/recovery.md)

Capability implementation in [DispatchService.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/dispatch/DispatchService.java).
