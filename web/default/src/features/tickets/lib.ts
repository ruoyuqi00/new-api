import type { TicketCategory, TicketPriority, TicketStatus } from './types'

export const ticketCategories: { value: TicketCategory; label: string }[] = [
  { value: 'general', label: 'General' },
  { value: 'model', label: 'Model usage issue' },
  { value: 'billing', label: 'Billing issue' },
  { value: 'topup', label: 'Recharge issue' },
  { value: 'refund', label: 'Manual Refund' },
  { value: 'account', label: 'Account issue' },
]

export function ticketCategoryTranslationKey(category: TicketCategory): string {
  return (
    ticketCategories.find((item) => item.value === category)?.label ?? 'General'
  )
}

export function ticketStatusTranslationKey(status: TicketStatus): string {
  switch (status) {
    case 'pending_user':
      return 'Waiting for User'
    case 'pending_admin':
      return 'Waiting for Support'
    case 'closed':
      return 'Closed'
    default:
      return 'Open'
  }
}

export function ticketPriorityTranslationKey(priority: TicketPriority): string {
  switch (priority) {
    case 'urgent':
      return 'Urgent'
    case 'high':
      return 'High Priority'
    default:
      return 'Normal Priority'
  }
}
