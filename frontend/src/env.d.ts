/// <reference types="vite/client" />
import type { WailsAppBridge } from './types/api';

declare module '*.vue' {
  import type { DefineComponent } from 'vue';
  const component: DefineComponent<Record<string, unknown>, Record<string, unknown>, unknown>;
  export default component;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: Partial<WailsAppBridge> & Record<string, (...args: never[]) => Promise<unknown>>;
      };
    };
    runtime?: {
      EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => () => void;
      Environment?: () => Promise<{ buildType?: string; platform?: string; arch?: string }>;
    };
  }
}

export {};
