// composables/useCatalog.ts
// Catálogo SSR — intenta el endpoint unificado /api/get_catalog primero.
// Si no está disponible (entorno local pre-deploy), hace fallback a los
// endpoints individuales para mantener compatibilidad durante la transición.

export interface Product {
  id: number
  name: string
  brand: string
  price: string | number
  comparePrice?: number
  description: string
  category: string
  images?: string[]
  image?: string
  stock: number
  slug?: string
  benefits?: string[]
  usage?: string
  specs?: string
  variants?: string[]
  is_active?: boolean
  [key: string]: unknown
}

export interface Category {
  id: string
  label: string
  department: string
  style?: string
  accent?: string
  cover?: string
  icon?: string
  comingSoon?: boolean
  [key: string]: unknown
}

export function useCatalog() {
  const products      = useState<Product[]>('catalog-products',      () => [])
  const categories    = useState<Category[]>('catalog-categories',   () => [])
  const isLoaded      = useState<boolean>('catalog-isLoaded',        () => false)
  const isLoading     = useState<boolean>('catalog-isLoading',       () => false)
  const isRefreshing  = useState<boolean>('catalog-isRefreshing',    () => false)
  const lastFetchedAt = useState<number>('catalog-lastFetchedAt',    () => 0)
  const error         = useState<string | null>('catalog-error',     () => null)

  /**
   * Intenta primero el endpoint unificado /api/get_catalog (1 conexión MongoDB,
   * productos + categorías en paralelo vía goroutines en Go).
   * Si devuelve 404 (entorno local antes del deploy), hace fallback a los dos
   * endpoints individuales con Promise.all para mantener compatibilidad.
   *
   * Cuando ya hay productos en memoria y se fuerza recarga (`silent` o productos > 0),
   * actualiza en segundo plano usando `isRefreshing` sin vaciar ni parpadear el grid.
   */
  const fetchCatalog = async (force = false, opts: { silent?: boolean } = {}) => {
    if (isLoaded.value && !force) return { success: true }
    if (isLoading.value || isRefreshing.value) return { success: false }

    const hasExistingData = products.value.length > 0
    const runSilently = opts.silent ?? hasExistingData

    if (runSilently) {
      isRefreshing.value = true
    } else {
      isLoading.value = true
    }
    error.value = null

    try {
      // ── Intento 1: endpoint unificado (producción con cache busting si es forzado) ──
      const catalogUrl = force ? `/api/get_catalog?_t=${Date.now()}` : '/api/get_catalog'
      const res = await $fetch<{
        ok: boolean
        products: Product[]
        categories: Category[]
      }>(catalogUrl).catch(() => null)

      if (res?.ok) {
        products.value      = (res.products || []).filter(p => p.is_active !== false)
        categories.value    = res.categories
        isLoaded.value      = true
        lastFetchedAt.value = Date.now()
        return { success: true }
      }

      // ── Fallback: endpoints individuales (local / pre-deploy) ──
      const tParam = force ? `?_t=${Date.now()}` : ''
      const [resProd, resCat] = await Promise.all([
        $fetch<{ ok: boolean; products: Product[] }>(`/api/get_products${tParam}`),
        $fetch<{ ok: boolean; categories: Category[] }>(`/api/get_categories${tParam}`),
      ])

      if (resProd.ok && resCat.ok) {
        products.value      = (resProd.products || []).filter(p => p.is_active !== false)
        categories.value    = resCat.categories
        isLoaded.value      = true
        lastFetchedAt.value = Date.now()
        return { success: true }
      }

      throw new Error('Los endpoints devolvieron ok=false')

    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Falló la conexión o error de red'
      // Si ya teníamos catálogo en pantalla en un refresco silencioso, no romper la vista
      if (import.meta.client && !hasExistingData) {
        error.value = msg
      }
      console.error('Error cargando catálogo:', err)
      return { success: false, error: msg }
    } finally {
      isLoading.value    = false
      isRefreshing.value = false
    }
  }

  /**
   * Revalida silenciosamente en segundo plano solo si el catálogo en memoria
   * supera el tiempo `maxAgeMs` (por defecto 60s), evitando recargas redundantes
   * y parpadeos al volver a la tienda.
   */
  const revalidateIfStale = (maxAgeMs = 60_000) => {
    if (!isLoaded.value) return fetchCatalog()
    if (Date.now() - lastFetchedAt.value > maxAgeMs) {
      return fetchCatalog(true, { silent: true })
    }
    return Promise.resolve({ success: true })
  }

  const invalidateCatalog = () => {
    isLoaded.value = false
    return fetchCatalog(true, { silent: products.value.length > 0 })
  }

  return {
    products,
    categories,
    isLoading,
    isRefreshing,
    isLoaded,
    error,
    fetchCatalog,
    revalidateIfStale,
    invalidateCatalog,
  }
}
