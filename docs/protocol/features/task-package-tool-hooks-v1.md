# Blocking tool hooks

English | [中文](task-package-tool-hooks-v1.zh.md)

Heartbeat capability identifier: `TASK_PACKAGE_TOOL_HOOKS_V1`.

Supports blocking tool hooks in a task package. An executor must advertise this feature to receive a package that requires them.

## Example declaration

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "TASK_PACKAGE_TOOL_HOOKS_V1"
  ]
}
```

## Related protocol

- [Accept a dispatch](../tasks/dispatch.md)

Capability implementation in [WsDispatchTransport.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/WsDispatchTransport.java).
