// The icons are our own files. The library gets them from the internet if
// this module does not run before the first component.
import { registerIconLibrary } from './lib/webawesome/components/icon/library.js';

registerIconLibrary('default', {
  resolver: (name) => new URL(`./lib/icons/${name}.svg`, import.meta.url).href,
});
