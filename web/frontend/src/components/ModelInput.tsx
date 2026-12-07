import type { EngineModel } from '../lib/provider';

/**
 * Free-text model id with the engine's known models as suggestions. A datalist
 * rather than a select: the CLIs accept ids newer than any list we ship.
 */
export function ModelInput({
  id,
  value,
  onChange,
  models,
  placeholder = 'Engine default',
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  models: EngineModel[];
  placeholder?: string;
}) {
  return (
    <>
      <input
        id={id}
        list={`${id}-options`}
        value={value}
        onChange={e => onChange(e.target.value)}
        placeholder={placeholder}
        className="op-field block w-full rounded-lg border border-border-1 bg-surface-2 text-text-0 px-3.5 text-sm placeholder:text-text-3 focus:ring-0"
      />
      <datalist id={`${id}-options`}>
        {models.map(m => (
          <option key={m.id} value={m.id}>
            {m.name}
          </option>
        ))}
      </datalist>
    </>
  );
}
