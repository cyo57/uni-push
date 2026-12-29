import { Suspense, useState } from "react";
import validator from "@rjsf/validator-ajv8";
import SchemaForm from "@rjsf/core";
export function SchemaFields({ schema, prefix, values = {} }: any) {
  const [data, set] = useState<Record<string, any>>(() =>
    Object.fromEntries(
      Object.entries(values || {}).map(([k, v]) => {
        const type = schema.properties?.[k]?.type;
        if (
          ["number", "integer", "array", "object", "boolean"].includes(type)
        ) {
          try {
            return [k, JSON.parse(String(v))];
          } catch {
            return [k, v];
          }
        }
        return [k, v];
      }),
    ),
  );
  const ui = Object.fromEntries(
    Object.entries(schema.properties || {})
      .filter(([, def]: any) => def.writeOnly)
      .map(([k]) => [k, { "ui:widget": "password" }]),
  );
  return (
    <Suspense fallback="加载表单…">
      <SchemaForm
        tagName="div"
        idPrefix="plugin"
        schema={schema}
        uiSchema={ui}
        validator={validator}
        formData={data}
        liveValidate="onBlur"
        showErrorList={false}
        onChange={(e) => set(e.formData || {})}
      >
        <span />
      </SchemaForm>
      {Object.entries(data)
        .filter(([, v]) => v !== undefined)
        .map(([k, v]) => (
          <input
            type="hidden"
            key={k}
            name={prefix + k}
            value={typeof v === "string" ? v : JSON.stringify(v)}
          />
        ))}
    </Suspense>
  );
}
