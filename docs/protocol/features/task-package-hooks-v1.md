# Task package hooks

English | [中文](task-package-hooks-v1.zh.md)

Heartbeat capability identifier: `TASK_PACKAGE_HOOKS_V1`.

Supports hooks declared in the task package. In 1.4.1 an executor can still receive a package with ordinary hooks without advertising this feature.

## Example declaration

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "TASK_PACKAGE_HOOKS_V1"
  ]
}
```

## Related protocol

- [Accept a dispatch](../tasks/dispatch.md)

Capability implementation in [WsDispatchTransport.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/WsDispatchTransport.java).
