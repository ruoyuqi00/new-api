import type { VideoTaskSummary } from '../types'

export function getVideoTaskCharge(
  billing: VideoTaskSummary['billing']
):
  | { quota: number; label: 'Final charge' | 'Recorded cost' | 'Reserved' }
  | undefined {
  if (billing.final_quota != null) {
    return { quota: billing.final_quota, label: 'Final charge' }
  }
  if (billing.recorded_quota != null) {
    return { quota: billing.recorded_quota, label: 'Recorded cost' }
  }
  if (
    billing.reserved_quota != null &&
    (billing.state === 'pending' || billing.state === 'awaiting_settlement')
  ) {
    return { quota: billing.reserved_quota, label: 'Reserved' }
  }
  return undefined
}
