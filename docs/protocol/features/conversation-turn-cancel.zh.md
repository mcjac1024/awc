# 取消会话轮次

[English](conversation-turn-cancel.md) | 中文

心跳能力标识为 `CONVERSATION_TURN_CANCEL`。

支持按轮次取消。取消帧带 `dispatchAttempt` 时，只停止对应的派发尝试。

## 声明示例

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "CONVERSATION_TURN_CANCEL"
  ]
}
```

## 相关协议

- [CONVERSATION_TURN_CANCEL](../messages/conversation-turn-cancel.zh.md)

能力定义与使用见[WsConversationTransport.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/WsConversationTransport.java)。
