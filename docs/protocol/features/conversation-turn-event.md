# Turn events

English | [中文](conversation-turn-event.zh.md)

Heartbeat capability identifier: `CONVERSATION_TURN_EVENT`.

Report events before the turn finishes. Each event has a sequence number and its payload can span multiple chunks.

## Example declaration

```json
{
  "type": "HEARTBEAT",
  "protocolFeatures": [
    "CONVERSATION_TURN_EVENT"
  ]
}
```

## Related protocol

- [CONVERSATION_TURN_EVENT](../messages/conversation-turn-event.md)

Capability implementation in [InboundFrameRouter.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/websocket/InboundFrameRouter.java).
