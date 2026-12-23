import { isLocalEnv } from '@/lib/env';
import { readDemoPlate, RENDITION_WIDTHS } from '../../_lib/demo-media';

const notFound = () => new Response('Not found', { status: 404 });

/**
 * Serves the demo plates of seed/demo/media to the lot preview, so that they never
 * have to be copied into the public folder.
 *
 * Image paths do not pass through the proxy (its matcher leaves static file names
 * alone), so the rule that /dev exists only in the local environment is enforced
 * here as well, before anything is read.
 */
export async function GET(request: Request, context: { params: Promise<{ file: string[] }> }) {
  if (!isLocalEnv()) return notFound();

  const { file } = await context.params;
  const requested = new URL(request.url).searchParams.get('w');
  const width = requested === null ? undefined : Number(requested);
  if (width !== undefined && !RENDITION_WIDTHS.includes(width)) return notFound();

  const plate = await readDemoPlate(file.join('/'), width);
  if (!plate) return notFound();

  return new Response(plate.body, {
    headers: {
      'Content-Type': 'image/jpeg',
      'Content-Length': String(plate.byteLength),
      'Cache-Control': 'private, max-age=600',
      'X-Content-Type-Options': 'nosniff',
    },
  });
}
