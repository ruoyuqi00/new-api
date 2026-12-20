import { createFileRoute, redirect } from '@tanstack/react-router'

import { TicketDetail } from '@/features/tickets'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/admin-tickets/$ticketId')(
  {
    beforeLoad: () => {
      if (
        (useAuthStore.getState().auth.user?.role ?? ROLE.GUEST) < ROLE.ADMIN
      ) {
        throw redirect({ to: '/403' })
      }
    },
    component: RouteComponent,
  }
)

function RouteComponent() {
  const { ticketId } = Route.useParams()
  return <TicketDetail ticketId={Number(ticketId)} isAdmin />
}
