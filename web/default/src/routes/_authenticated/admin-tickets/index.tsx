import { createFileRoute, redirect } from '@tanstack/react-router'

import { TicketList } from '@/features/tickets'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/admin-tickets/')({
  beforeLoad: () => {
    if ((useAuthStore.getState().auth.user?.role ?? ROLE.GUEST) < ROLE.ADMIN) {
      throw redirect({ to: '/403' })
    }
  },
  component: () => <TicketList isAdmin />,
})
