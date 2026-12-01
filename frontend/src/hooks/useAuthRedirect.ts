import { useCallback } from "react"
import { useRouter } from "next/navigation"
import { useLocale } from "next-intl"

// --- Hook ---

// useAuthRedirect returns a callback that ends a dead /manage session: it forgets
// the cached user and sends the visitor to the localized login page. Shared by
// every manage page that has to react to an expired session.
function useAuthRedirect(): () => void {
  const router = useRouter()
  const locale = useLocale()

  return useCallback((): void => {
    localStorage.removeItem("manage_user")
    router.replace(`/${locale}/manage`)
  }, [router, locale])
}

// --- Export ---

export { useAuthRedirect }
