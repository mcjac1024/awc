# Workflow stage timing

English | [中文](step-timing.zh.md)

When `stageTimingEnabled` is true in the task package’s `policy.json`, send start, timing and terminal events in `TASK_PROGRESS.runtimeEvent`. Identify the step with `stepId` and supply `eventTime` in Unix milliseconds.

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

Start with `step.started` and finish with `step.completed`, `step.failed` or `step.cancelled`. Reuse `segmentId` when resending a segment. Set `complete` when the segment is final.

The sum of processing, external wait, other wait and unknown time must equal `elapsedMs`. Durations are nonnegative integers. Observation delay cannot exceed processing time. Group counts and milliseconds by target, operation and kind in `operations`. The platform aggregates up to 32 groups.

See [StepTimingSummaries.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/workitem/StepTimingSummaries.java).
