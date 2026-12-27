/**
 * Runs work one at a time: the calls made while it runs become a single run
 * after it. Work handles its own errors.
 */
export function coalesce(work: () => Promise<unknown>): () => void {
  let running = false
  let again = false
  const run = async () => {
    running = true
    try {
      while (again) {
        again = false
        await work()
      }
    } finally {
      running = false
    }
  }
  return () => {
    again = true
    if (!running) void run()
  }
}
