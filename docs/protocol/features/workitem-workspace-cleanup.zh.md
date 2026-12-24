# 工单工作区清理

[English](workitem-workspace-cleanup.md) | 中文

心跳能力标识为 `WORKITEM_WORKSPACE_CLEANUP`。

支持按工单版本清理工作区。

## 声明示例

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "WORKITEM_WORKSPACE_CLEANUP"
  ]
}
```

## 相关协议

- [WORKITEM_WORKSPACE_CLEANUP](../messages/workitem-workspace-cleanup.zh.md)

能力定义与使用见[WorkspaceCleanupTask.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/workspace/WorkspaceCleanupTask.java)、[WsWorkspaceCleanupTransport.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/workspace/WsWorkspaceCleanupTransport.java)。
