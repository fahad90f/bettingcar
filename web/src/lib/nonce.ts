/*
 * The Content Security Policy allows a <style> element only if it carries this
 * request's nonce (see lib/security/headers.ts). Two libraries create such elements
 * in the browser: the scroll lock behind Radix dialogs and sheets, and the Radix
 * select viewport. Both are given the nonce from here.
 */

declare global {
  // The convention that style-injecting libraries (get-nonce, used by Radix) read.
  var __webpack_nonce__: string | undefined;
}

let cached: string | undefined;

/**
 * The nonce of the current document, in the browser. The attribute's value is hidden
 * from the DOM once parsed, but the `nonce` property of a script element still has it.
 */
export function documentNonce(): string | undefined {
  if (typeof document === 'undefined') return undefined;
  cached ??= document.querySelector<HTMLScriptElement>('script[nonce]')?.nonce || undefined;
  return cached;
}

/** Makes the nonce available to libraries that inject <style> elements at run time. */
export function shareNonceWithStyleInjectors(): void {
  const nonce = documentNonce();
  if (nonce) globalThis.__webpack_nonce__ = nonce;
}
