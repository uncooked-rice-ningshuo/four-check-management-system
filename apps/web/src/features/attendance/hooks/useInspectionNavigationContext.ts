import { useQuery } from '@tanstack/react-query'
import { navigationContextOptions } from '../../../shared/api/inspectionOptionsApi'

// Batch reviewers need calendar metadata to reach the review drawer. The review
// purpose returns only configured review scopes, while record visibility remains
// governed by the normal view endpoints.
export function useInspectionNavigationContext(typeCode: string) {
  return useQuery({
    queryKey: ['inspection-navigation-context', typeCode],
    queryFn: () => navigationContextOptions(typeCode),
  })
}
