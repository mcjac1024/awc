# 轮次内的 ACP 交互

[English](conversation-acp-interaction-v1.md) | 中文

心跳能力标识为 `CONVERSATION_ACP_INTERACTION_V1`。

支持轮次中的 ACP 交互。执行器通过轮次事件发出提问，平台用同一轮次的答复消息投递用户选择。

## 声明示例

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "CONVERSATION_ACP_INTERACTION_V1"
  ]
}
```

## 相关协议

- [CONVERSATION_TURN_EVENT](../messages/conversation-turn-event.zh.md)
- [CONVERSATION_ELICITATION_REPLY](../messages/conversation-elicitation-reply.zh.md)

能力定义与使用见[WsConversationTransport.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/WsConversationTransport.java)、[AgentConversationService.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/conversation/AgentConversationService.java)。
