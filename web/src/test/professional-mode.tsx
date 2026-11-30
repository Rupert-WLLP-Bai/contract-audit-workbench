// File metadata (manifest mirror):
// Purpose: Provides a test wrapper for exercising professional-mode disclosures with an accessible switch and a supplied or shared test actor.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { Switch } from "antd";
import type { PropsWithChildren } from "react";
import type { Actor } from "../api/types";
import { ProfessionalModeProvider, useProfessionalMode } from "../components/app-shell-preferences";
import { testActor } from "./session";

function ProfessionalSwitch() {
  const { enabled, setEnabled } = useProfessionalMode();
  return <Switch aria-label="专业模式" checked={enabled} onChange={setEnabled} />;
}

export function professionalModeWrapper(actor: Actor = testActor()) {
  return function ProfessionalWrapper({ children }: PropsWithChildren) {
    return (
      <ProfessionalModeProvider actor={actor}>
        <ProfessionalSwitch />
        {children}
      </ProfessionalModeProvider>
    );
  };
}
