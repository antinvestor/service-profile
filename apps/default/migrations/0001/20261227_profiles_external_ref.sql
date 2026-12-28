-- Copyright 2023-2026 Ant Investor Ltd
--
-- Licensed under the Apache License, Version 2.0 (the "License");
-- you may not use this file except in compliance with the License.
-- You may obtain a copy of the License at
--
--      http://www.apache.org/licenses/LICENSE-2.0
--
-- Unless required by applicable law or agreed to in writing, software
-- distributed under the License is distributed on an "AS IS" BASIS,
-- WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
-- See the License for the specific language governing permissions and
-- limitations under the License.

-- A caller-owned external reference makes profile creation idempotent: the
-- same reference returns the existing profile instead of creating a
-- duplicate (for example an ATS company workspace provisioning its
-- institution profile). References are globally unique among live profiles.
CREATE UNIQUE INDEX IF NOT EXISTS uq_profiles_external_ref
    ON profiles ((properties->>'external_ref'))
    WHERE properties ? 'external_ref' AND deleted_at IS NULL;
