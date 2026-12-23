import { Container, type ContainerSize } from '@/components/ui/container';
import { LoadingRegion, Skeleton, SkeletonText } from '@/components/ui/skeleton';

/**
 * The loading state of a whole page: a title, a lead and a few lines, held still.
 * For the `loading.tsx` of a segment that is allowed one; there is deliberately none
 * at the root (see CONVENTIONS.md, "Status codes and loading"). A route with a known
 * layout should mirror that layout instead.
 */
export function PageLoading({
  label = 'Loading page',
  size = 'page',
}: {
  label?: string;
  size?: ContainerSize;
}) {
  return (
    <Container size={size} className="py-section">
      <LoadingRegion label={label}>
        <Skeleton className="h-4 w-24" />
        <Skeleton className="mt-5 h-10 w-full max-w-xl" />
        <SkeletonText lines={2} className="mt-6 max-w-2xl" />
        <Skeleton className="mt-10 h-px w-full" />
        <SkeletonText lines={4} className="mt-10 max-w-3xl" />
      </LoadingRegion>
    </Container>
  );
}
