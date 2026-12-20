import { useQuery } from '@tanstack/react-query'

import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { listTickets } from './api'

export function usePendingTicketCount(
  options: {
    enabled?: boolean
    poll?: boolean
  } = {}
) {
  const userId = useAuthStore((s) => s.auth.user?.id)
  const role = useAuthStore((s) => s.auth.user?.role ?? ROLE.GUEST)

  return useQuery({
    queryKey: ['tickets', 'pending-admin-count', userId],
    enabled: options.enabled !== false && role >= ROLE.ADMIN && !!userId,
    queryFn: async () => {
      const result = await listTickets(true, {
        status: 'awaiting_admin',
        page: 1,
        page_size: 1,
      })
      if (!result.success || !result.data) {
        throw new Error(result.message || 'Unable to count pending tickets')
      }
      return result.data.total
    },
    staleTime: 15_000,
    refetchInterval: options.poll ? 30_000 : false,
  })
}

export function useUnreadTicketCount(poll = false) {
  const userId = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['tickets', 'unread-user-count', userId],
    enabled: !!userId,
    queryFn: async () => {
      const result = await listTickets(false, {
        status: 'unread',
        page: 1,
        page_size: 1,
      })
      if (!result.success || !result.data) {
        throw new Error(result.message || 'Unable to count unread tickets')
      }
      return result.data.total
    },
    staleTime: 15_000,
    refetchInterval: poll ? 30_000 : false,
  })
}
