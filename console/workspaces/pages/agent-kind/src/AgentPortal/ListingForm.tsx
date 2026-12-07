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

import { useCallback, useState } from "react";
import {
  Autocomplete,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Grid,
  Stack,
  Typography,
} from "@wso2/oxygen-ui";
import { EntityAvatar, TextInput, useFormValidation } from "@agent-management-platform/views";
import { useUnsavedChangesGuard } from "@agent-management-platform/shared-component";
import { AGENT_PORTAL_LISTING_LIMITS as LIMITS } from "@agent-management-platform/types";
import { listingSchema, tagError, type ListingFormValues } from "./listingSchema";

/** The catalog card staff will see, drawn from the form as it is typed. */
function CatalogCardPreview({ values }: { values: ListingFormValues }) {
  const name = values.displayName.trim() || "Display name";
  return (
    <Stack spacing={1}>
      <Typography variant="body2" color="text.secondary">
        Preview in the portal catalog
      </Typography>
      <Card variant="outlined">
        <CardContent>
          <Stack spacing={1.5}>
            <Stack direction="row" spacing={1.5} alignItems="center">
              <EntityAvatar name={name} shape="rounded" />
              <Typography variant="subtitle1" fontWeight={600} noWrap>
                {name}
              </Typography>
            </Stack>
            <Typography
              variant="body2"
              color="text.secondary"
              sx={{
                display: "-webkit-box",
                WebkitLineClamp: 2,
                WebkitBoxOrient: "vertical",
                overflow: "hidden",
                minHeight: "2.5em",
              }}
            >
              {values.description.trim() || "Your description appears here."}
            </Typography>
            {values.tags.length > 0 && (
              <Stack direction="row" spacing={1} useFlexGap flexWrap="wrap">
                {values.tags.map((tag) => (
                  <Chip key={tag} label={tag} size="small" variant="outlined" />
                ))}
              </Stack>
            )}
            <Box>
              <Button variant="outlined" size="small" disabled>
                Start chat
              </Button>
            </Box>
          </Stack>
        </CardContent>
      </Card>
      <Typography variant="caption" color="text.secondary">
        Updates as you type
      </Typography>
    </Stack>
  );
}

export interface ListingFormProps {
  initialValues: ListingFormValues;
  submitLabel: string;
  submittingLabel: string;
  isSubmitting: boolean;
  /** Resolves when saved; rejects (the hook shows why) to keep the form as it is. */
  onSubmit: (values: ListingFormValues) => Promise<void>;
  /** Where Cancel and a successful save go. */
  onDone: () => void;
}

/** The create and edit listing pages' form: details on the left, the card preview on the right. */
export function ListingForm({
  initialValues,
  submitLabel,
  submittingLabel,
  isSubmitting,
  onSubmit,
  onDone,
}: ListingFormProps) {
  const [values, setValues] = useState<ListingFormValues>(initialValues);
  const [tagInput, setTagInput] = useState("");
  const [tagMessage, setTagMessage] = useState<string>();
  const { errors, validateField, validateForm, setFieldError } =
    useFormValidation<ListingFormValues>(listingSchema);

  // Prefilled values on the edit page are not changes; only what the user types is.
  const isDirty =
    values.displayName !== initialValues.displayName ||
    values.description !== initialValues.description ||
    values.tags.join("\n") !== initialValues.tags.join("\n");
  const { allowNavigation } = useUnsavedChangesGuard(isDirty);

  const setText = useCallback(
    (field: "displayName" | "description", value: string) => {
      setValues((prev) => ({ ...prev, [field]: value }));
      setFieldError(field, validateField(field, value));
    },
    [setFieldError, validateField],
  );

  // freeSolo hands back the whole list; only a newly typed tag needs checking.
  const handleTagsChange = useCallback(
    (next: string[]) => {
      const added = next.length > values.tags.length ? next[next.length - 1] : undefined;
      if (added === undefined) {
        setValues((prev) => ({ ...prev, tags: next }));
        setTagMessage(undefined);
        return;
      }
      const message = tagError(added, values.tags);
      if (message) {
        setTagMessage(message);
        return;
      }
      setValues((prev) => ({ ...prev, tags: [...prev.tags, added.trim()] }));
      setTagInput("");
      setTagMessage(undefined);
    },
    [values.tags],
  );

  const handleSubmit = useCallback(async () => {
    if (!validateForm(values)) return;
    try {
      await onSubmit(values);
    } catch {
      return;
    }
    allowNavigation(onDone);
  }, [allowNavigation, onDone, onSubmit, validateForm, values]);

  const canSubmit =
    Boolean(values.displayName.trim()) &&
    !errors.displayName &&
    !errors.description &&
    !isSubmitting;

  return (
    <Stack spacing={3}>
      <Grid container spacing={4}>
        <Grid size={{ xs: 12, lg: 7 }}>
          <Stack spacing={2}>
            <TextInput
              label="Display name"
              placeholder="e.g. HR Assistant"
              value={values.displayName}
              maxLength={LIMITS.DISPLAY_NAME}
              hideCharacterCount={values.displayName.length < LIMITS.DISPLAY_NAME - 10}
              error={Boolean(errors.displayName)}
              helperText={errors.displayName}
              onChange={(event) => setText("displayName", event.target.value)}
            />
            <TextInput
              label="Description (optional)"
              placeholder="e.g. Answers leave and HR policy questions"
              value={values.description}
              multiline
              minRows={3}
              maxLength={LIMITS.DESCRIPTION}
              hideCharacterCount={values.description.length < LIMITS.DESCRIPTION - 100}
              error={Boolean(errors.description)}
              helperText={errors.description}
              onChange={(event) => setText("description", event.target.value)}
            />
            <Autocomplete
              multiple
              freeSolo
              options={[]}
              value={values.tags}
              inputValue={tagInput}
              onInputChange={(_event, value) => setTagInput(value)}
              onChange={(_event, next) => handleTagsChange(next as string[])}
              renderTags={(tags, getTagProps) =>
                tags.map((tag, index) => (
                  <Chip label={tag} size="small" {...getTagProps({ index })} key={tag} />
                ))
              }
              renderInput={(params) => (
                <TextInput
                  {...params}
                  label="Tags (optional)"
                  placeholder={values.tags.length ? "" : "e.g. HR, then press Enter"}
                  error={Boolean(tagMessage)}
                  helperText={
                    tagMessage ?? `Up to ${LIMITS.TAGS}. Staff can filter the catalog by tag.`
                  }
                />
              )}
            />
          </Stack>
        </Grid>
        <Grid size={{ xs: 12, lg: 5 }}>
          <CatalogCardPreview values={values} />
        </Grid>
      </Grid>
      <Stack direction="row" spacing={1}>
        <Button variant="outlined" onClick={() => allowNavigation(onDone)}>
          Cancel
        </Button>
        <Button
          variant="contained"
          disabled={!canSubmit}
          onClick={handleSubmit}
          startIcon={isSubmitting ? <CircularProgress size={16} color="inherit" /> : undefined}
        >
          {isSubmitting ? submittingLabel : submitLabel}
        </Button>
      </Stack>
    </Stack>
  );
}
