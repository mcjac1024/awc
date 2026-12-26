# Reclaim an active dispatch

English | [中文](recovery-claim.zh.md)

`POST /api/daemon/dispatches/{dispatchId}/recovery-claim`

After recovery, reclaim an active dispatch using its original dispatchId. Eligible states are DISPATCHED, ACKED and RUNNING.

## Request parameters

| Parameter | Location | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `dispatchId` | path | Integer | Yes | ID of this dispatch attempt for the work item. |
| `token` | query | String | Yes | Connection token of the executor assigned to this dispatch. |
| `grant` | JSON body | Object | Managed dispatch | Current execution grant for this same dispatch and owner. |
| `X-Autowonder-Execution-Grant` | Header | JSON object | Managed dispatch | Same grant value as the JSON body; do not mix grant snapshots. |

## Example request

Legacy executors omit the body. A managed executor sends the current grant both in the body and as the matching header:

```json
{"grant":{"fence":{"executorId":"42","workerGeneration":"3","executionEpoch":"9","dispatchId":"701","attempt":"1"},"expiresAt":"2026-12-25T10:00:00Z","credentialRef":"EXAMPLE"}}
```

The `X-Autowonder-Execution-Grant` header contains that same compact grant object (without the outer `grant` wrapper). Keep the executor token in the existing `token` query parameter.

## Response fields

| Field | JSON type | Description |
| --- | --- | --- |
| `allowed` | Boolean | The executor is allowed to continue this dispatch. |
| `status` | String | Current dispatch state. |
| `environmentVariables` | Object | Environment variable names and string values for this execution. |
| `executionGrant` | Object | Managed dispatch | Refreshed grant for the same owner and fence. |
| `resultOriginCapsule` | String | Managed dispatch | Original result-origin proof to preserve with the dispatch. |

## Successful response

```json
{
  "allowed": true,
  "status": "RUNNING",
  "environmentVariables": {
    "LANG": "C.UTF-8"
  },
  "executionGrant": {
    "fence": {"executorId":"42","workerGeneration":"3","executionEpoch":"9","dispatchId":"701","attempt":"1"},
    "expiresAt": "2026-12-25T10:01:00Z",
    "credentialRef": "EXAMPLE"
  },
  "resultOriginCapsule": "EXAMPLE"
}
```

HTTP 404 indicates a missing dispatch, 409 a dispatch that cannot currently be reclaimed, and 401 an authentication or write-permission failure. If a managed request is rejected, do not continue writes with the stale grant. A successful response renews the existing owner; it does not create a new attempt.

## Source

Handles the request and builds the response. [DaemonRecoveryClaimController.java](https://github.com/aliyun/alibabacloud-autowonder/blob/7856cd951f3e4b5cbe61286f09691b63a07fa0d7/src/main/java/com/aliyun/autowonder/dispatch/DaemonRecoveryClaimController.java)
