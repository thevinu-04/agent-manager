/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { Button, Stack } from "@wso2/oxygen-ui";
import { ExternalLink, LogOut, ShieldOff } from "@wso2/oxygen-ui-icons-react";
import { StateNotice } from "@agent-management-platform/views";
import { globalConfig } from "@agent-management-platform/types";

/**
 * Shown instead of the console to a signed-in user whose token holds no console scope,
 * typically an Agent Portal User. Without it, every console call would fail with 403.
 */
export function NoConsoleAccessNotice({ onLogout }: { onLogout: () => void }) {
  const agentPortalUrl = (globalConfig?.agentPortalUrl ?? "").trim();
  return (
    <Stack alignItems="center" justifyContent="center" sx={{ minHeight: "90vh", width: "100%", p: 4 }}>
      <StateNotice
        icon={ShieldOff}
        tone="warning"
        title="This account can't use the console"
        description={
          "Your roles don't include access to the Agent Manager console. If you use the Agent Portal, " +
          "open it instead. If you need the console, ask an admin to assign you a console role, " +
          "then sign out and sign in again."
        }
        actions={
          <>
            <Button variant="outlined" color="primary" startIcon={<LogOut size={18} />} onClick={onLogout}>
              Sign out
            </Button>
            {agentPortalUrl && (
              <Button variant="contained" color="primary" endIcon={<ExternalLink size={18} />} href={agentPortalUrl}>
                Open the Agent Portal
              </Button>
            )}
          </>
        }
      />
    </Stack>
  );
}
