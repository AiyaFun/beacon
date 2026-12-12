export type Edition = 'saas' | 'appliance' | 'private';

export type Capability =
  | 'aiAuthoredTools'
  | 'payment'
  | 'smsLogin'
  | 'oaLogin'
  | 'passwordLogin'
  | 'platformLlmChannel'
  | 'quotaBilling'
  | 'setupWizard'
  | 'botInboundWs'
  | 'localPublisher'
  | 'localShell'
  | 'localBrowser'
  | 'chatgptSubscription'
  | 'overseasLlm';

const MATRIX: Record<Edition, Record<Capability, boolean>> = {
  saas: {
    localPublisher: false,
    localShell: false,
    localBrowser: false,
    aiAuthoredTools: false,
    payment: true,
    smsLogin: true,
    oaLogin: false,
    passwordLogin: false,
    platformLlmChannel: true,
    quotaBilling: true,
    setupWizard: false,
    botInboundWs: false,
    chatgptSubscription: false,
    overseasLlm: false,
  },
  appliance: {
    localPublisher: true,
    localShell: true,
    localBrowser: true,
    aiAuthoredTools: true,
    payment: false,
    smsLogin: false,
    oaLogin: true,
    passwordLogin: true,
    platformLlmChannel: false,
    quotaBilling: false,
    setupWizard: true,
    botInboundWs: true,
    chatgptSubscription: true,
    overseasLlm: true,
  },
  private: {
    localPublisher: true,
    localShell: true,
    localBrowser: true,
    aiAuthoredTools: true,
    payment: false,
    smsLogin: false,
    oaLogin: true,
    passwordLogin: true,
    platformLlmChannel: false,
    quotaBilling: false,
    setupWizard: true,
    botInboundWs: false,
    chatgptSubscription: true,
    overseasLlm: true,
  },
};

const EDITIONS = Object.keys(MATRIX) as Edition[];

export function knownEditions(): readonly Edition[] {
  return EDITIONS;
}

export function edition(): Edition {
  if (typeof process !== 'undefined' && process.env?.BEACON_EDITION) {
    const val = process.env.BEACON_EDITION as Edition;
    if (MATRIX[val]) return val;
  }
  return 'saas';
}

export function can(cap: Capability, targetEdition: Edition = edition()): boolean {
  return MATRIX[targetEdition]?.[cap] ?? false;
}
