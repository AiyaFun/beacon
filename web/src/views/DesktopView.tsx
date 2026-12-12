'use client';

import React, { useState, useEffect } from 'react';
import { DesktopView as DesktopClientView } from '../app/(app)/desktop/DesktopView';
import { pickDesktopBuild, type DesktopManifest } from '@/lib/downloads';

export default function DesktopView() {
  const [manifest, setManifest] = useState<DesktopManifest | null>(null);

  useEffect(() => {
    fetch('/downloads/desktop.manifest.json')
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (data?.version && Array.isArray(data?.builds)) {
          setManifest(data);
        }
      })
      .catch(() => {});
  }, []);

  const ua = typeof navigator !== 'undefined' ? navigator.userAgent : '';
  const recommended = pickDesktopBuild(manifest, ua);

  return (
    <DesktopClientView
      manifest={manifest}
      recommended={recommended}
      localService={false}
      appliance={null}
      canUpdate={false}
      serverVersion="1.3.85"
    />
  );
}
