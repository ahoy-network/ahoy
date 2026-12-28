import { Link } from 'react-router-dom'

export function NotFoundPage() {
  return (
    <div className="space-y-2">
      <h1 className="text-base font-semibold">Page not found</h1>
      <Link to="/" className="text-sm underline">
        Back home
      </Link>
    </div>
  )
}
