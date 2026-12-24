# 执行环境变量

[English](agent-environment-variables-v1.md) | 中文

心跳能力标识为 `AGENT_ENVIRONMENT_VARIABLES_V1`。

接收派单或会话轮次里的 `environmentVariables`，它是本次执行的变量名到字符串值的映射。

## 声明示例

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "AGENT_ENVIRONMENT_VARIABLES_V1"
  ]
}
```

## 相关协议

- [TASK_DISPATCH](../messages/task-dispatch.zh.md)
- [CONVERSATION_TURN](../messages/conversation-turn.zh.md)

能力定义与使用见[WsDispatchTransport.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/WsDispatchTransport.java)、[WsConversationTransport.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/WsConversationTransport.java)。
