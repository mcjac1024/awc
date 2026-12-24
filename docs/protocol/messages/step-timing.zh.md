# 工作流阶段计时

[English](step-timing.md) | 中文

任务包 `policy.json` 中的 `stageTimingEnabled` 为 `true` 时，通过 `TASK_PROGRESS.runtimeEvent` 上报步骤开始、计时和结束事件。用 `stepId` 关联步骤，`eventTime` 为 Unix 毫秒时间戳。

```json
{
  "type": "TASK_PROGRESS",
  "dispatchId": 701,
  "runtimeEvent": {
    "eventType": "step.timing",
    "eventId": "701-42-summary",
    "eventTime": 1795680001200,
    "stepId": 42,
    "timing": {
      "version": 1, "segmentId": "701-42-a", "complete": true,
      "elapsedMs": 1200, "processingMs": 900, "externalWaitMs": 300,
      "otherWaitMs": 0, "unknownMs": 0, "observationDelayMs": 0,
      "operations": [{"target":"platform","operation":"approval","kind":"external","count":1,"durationMs":300}]
    }
  }
}
```

以 `step.started` 开始，以 `step.completed`、`step.failed` 或 `step.cancelled` 结束。`segmentId` 标识计时片段，重复发送同一片段时沿用原值。`complete` 表示片段统计是否完整。

总时长 `elapsedMs` 等于处理、外部等待、其他等待和未知时长之和。各项为非负整数，观测延迟 `observationDelayMs` 不能超过处理时长。`operations` 按目标、操作名和类别汇总次数和毫秒数。平台最多聚合 32 组。

服务端校验见[StepTimingSummaries.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/workitem/StepTimingSummaries.java)。
