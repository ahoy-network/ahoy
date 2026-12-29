import { AppsCard } from '@/components/AppsCard'
import { ComputersCard } from '@/components/ComputersCard'

/** Where the caller and their agents are connected. */
export function ConnectionsPage() {
  return (
    <div className="space-y-10">
      <h2 className="sr-only">Connections</h2>
      <ComputersCard />
      <AppsCard />
    </div>
  )
}
