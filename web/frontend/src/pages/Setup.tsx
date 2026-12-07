import { useState, useEffect } from 'react';
import { useNavigate } from 'react-router';
import { ArrowLeft, AlertTriangle, CheckCircle, Cpu } from 'lucide-react';
import { Button } from '../components/Button';
import { Input, Textarea } from '../components/Input';
import { api, type User } from '../lib/api';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../components/Toast';

import { PRESET_AVATARS } from '../lib/avatars';
import { ENGINES, engineLabel } from '../lib/provider';

export function Setup() {
  const navigate = useNavigate();
  const { login } = useAuth();
  const { toast } = useToast();
  const [step, setStep] = useState(0);
  const [loading, setLoading] = useState(false);

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');

  const [agentName, setAgentName] = useState('Chief');
  const [agentAvatar, setAgentAvatar] = useState('/avatars/avatar-4.webp');
  const [agentGoal, setAgentGoal] = useState('');
  const [setupComplete, setSetupComplete] = useState(false);

  // Which engine CLIs are installed and logged in. null = still checking.
  const [available, setAvailable] = useState<string[] | null>(null);
  const [provider, setProvider] = useState('');

  useEffect(() => {
    api.get<Record<string, unknown>>('/system/prerequisites')
      .then(data => {
        const found = ENGINES.filter(id => data[`${id}_available`] === true);
        setAvailable(found);
        const current = typeof data.provider === 'string' ? data.provider : '';
        setProvider(found.includes(current as typeof found[number]) ? current : (found[0] ?? ''));
      })
      .catch(() => setAvailable([]));
  }, []);

  const [errors, setErrors] = useState<Record<string, string>>({});

  const validateStep1 = () => {
    const errs: Record<string, string> = {};
    if (!username.trim()) errs.username = 'Username is required';
    if (username.length < 3) errs.username = 'Username must be at least 3 characters';
    if (!password) errs.password = 'Password is required';
    if (password.length < 8) errs.password = 'Password must be at least 8 characters';
    if (password !== confirmPassword) errs.confirmPassword = 'Passwords do not match';
    setErrors(errs);
    return Object.keys(errs).length === 0;
  };

  const handleNext = () => {
    if (step === 0) {
      setStep(1);
    } else if (step === 1) {
      if (validateStep1()) setStep(2);
    } else if (step === 2) {
      handleInit();
    } else if (step === 3) {
      handlePersonalize();
    }
  };

  const handleInit = async () => {
    setLoading(true);
    try {
      await api.post<{ user: User }>('/setup/init', {
        username,
        password,
        display_name: username,
        // Empty = seed the whole starter staff enabled.
        enabled_roles: [],
        provider,
      });
      await login(username, password);
      setSetupComplete(true);
      setStep(3);
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Setup failed');
    } finally {
      setLoading(false);
    }
  };

  const handlePersonalize = async () => {
    setLoading(true);
    try {
      await api.post('/setup/personalize', {
        name: agentName.trim() || 'Chief',
        avatar_path: agentAvatar,
        goal: agentGoal.trim() || undefined,
      });
      navigate('/chat');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Personalization failed');
    } finally {
      setLoading(false);
    }
  };

  const steps = [
    {
      title: 'Welcome to OpenPaw',
      content: (
        <div className="text-center space-y-4">
          <img
            src="/icon.webp"
            alt="OpenPaw"
            className="w-24 h-24 mx-auto drop-shadow-[0_0_24px_rgba(232,75,165,0.35)]"
          />
          <div>
            <h2 className="text-2xl font-bold text-text-0 text-balance">Welcome to OpenPaw</h2>
            <p className="text-text-2 mt-2 max-w-sm mx-auto text-balance leading-relaxed">
              A small staff of agents that chat with you, hand work to each other, use your own tools, and file reports to your inbox.
            </p>
          </div>
        </div>
      ),
    },
    {
      title: 'Create your account',
      lead: 'You sign in with this on every device.',
      content: (
        <div className="space-y-4">
          <Input label="Username" name="username" autoComplete="username" value={username} onChange={e => setUsername(e.target.value)} error={errors.username} autoFocus />
          <Input label="Password" name="new-password" type="password" autoComplete="new-password" value={password} onChange={e => setPassword(e.target.value)} placeholder="At least 8 characters" error={errors.password} />
          <Input label="Confirm password" name="confirm-password" type="password" autoComplete="new-password" value={confirmPassword} onChange={e => setConfirmPassword(e.target.value)} error={errors.confirmPassword} />
        </div>
      ),
    },
    {
      title: 'Choose a default engine',
      lead: 'Agents use the AI apps already signed in on this computer. Each agent can switch later.',
      content: (
        <div>
          {available === null ? (
            <p className="text-sm text-text-2 text-center">Looking for installed engines…</p>
          ) : available.length === 0 ? (
            <div className="flex items-start gap-3 p-3 rounded-lg border bg-surface-2 border-border-1">
              <AlertTriangle className="w-5 h-5 text-amber-400 flex-shrink-0 mt-0.5" />
              <p className="text-sm text-text-2">
                No engine found. Install and sign in to <span className="font-mono text-text-1">claude</span>, <span className="font-mono text-text-1">codex</span> or <span className="font-mono text-text-1">agy</span>, then reload this page. You can also continue and pick one later in Settings.
              </p>
            </div>
          ) : (
            <div className="space-y-2" role="radiogroup" aria-label="Default engine">
              {ENGINES.map(id => {
                const ok = available.includes(id);
                const selected = provider === id;
                return (
                  <button
                    key={id}
                    role="radio"
                    aria-checked={selected}
                    disabled={!ok}
                    onClick={() => setProvider(id)}
                    type="button"
                    className={`w-full flex items-center gap-3 h-12 px-3.5 rounded-lg border text-sm font-medium transition-colors ${
                      selected
                        ? 'border-accent-primary bg-accent-muted text-text-0'
                        : 'border-border-1 bg-surface-2 text-text-1 hover:border-text-3'
                    } ${ok ? 'cursor-pointer' : 'opacity-50 cursor-not-allowed'}`}
                  >
                    {selected ? (
                      <CheckCircle className="w-4 h-4 flex-shrink-0 text-accent-text" />
                    ) : (
                      <Cpu className="w-4 h-4 flex-shrink-0 text-text-3" />
                    )}
                    <span>{engineLabel(id)}</span>
                    <span className={`ml-auto text-xs font-normal ${ok ? 'text-green-400' : 'text-text-2'}`}>
                      {ok ? 'Ready' : 'Not installed'}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      ),
    },
    {
      title: 'Meet your chief of staff',
      lead: 'Your main contact. It answers you or hands work to the rest of the team.',
      content: (
        <div className="space-y-5">
          <img
            src={agentAvatar}
            alt=""
            className="w-20 h-20 mx-auto rounded-2xl shadow-lg shadow-black/20"
          />

          <Input
            label="Name"
            name="agent-name"
            value={agentName}
            onChange={e => setAgentName(e.target.value)}
            autoFocus
          />

          <fieldset>
            <legend className="block text-sm font-medium text-text-1 mb-1.5">Avatar</legend>
            <div className="max-h-40 overflow-y-auto rounded-lg border border-border-1 bg-surface-0 p-2">
              <div className="grid grid-cols-5 md:grid-cols-6 gap-2">
                {PRESET_AVATARS.map((path, i) => (
                  <button
                    key={path}
                    type="button"
                    onClick={() => setAgentAvatar(path)}
                    aria-label={`Select avatar ${i + 1}`}
                    aria-pressed={agentAvatar === path}
                    className={`aspect-square rounded-lg overflow-hidden border-2 transition-colors cursor-pointer ${
                      agentAvatar === path
                        ? 'border-accent-primary'
                        : 'border-transparent hover:border-border-1'
                    }`}
                  >
                    <img src={path} alt="" className="w-full h-full object-cover" />
                  </button>
                ))}
              </div>
            </div>
          </fieldset>

          <div>
            <Textarea
              label="What should the team focus on?"
              name="goal"
              value={agentGoal}
              onChange={e => setAgentGoal(e.target.value)}
              placeholder="Keep my launches on track and brief me each morning"
              rows={3}
              aria-describedby="goal-hint"
              className="min-h-24 resize-none"
            />
            <p id="goal-hint" className="text-xs text-text-2 mt-1.5">Optional. You can change it later in Chief's runbook.</p>
          </div>
        </div>
      ),
    },
  ];

  const currentStep = steps[step];

  const canGoBack = step > 0 && !setupComplete;

  return (
    <div className="min-h-screen flex justify-center px-4 pt-[10vh] pb-10 relative">
      <div
        className="fixed inset-0 bg-cover bg-center bg-no-repeat"
        style={{ backgroundImage: 'url(/preset-bg/bg-1.webp)' }}
      />
      <div className="fixed inset-0 bg-black/85" />

      <div className="w-full max-w-md relative z-10">
        <div className="flex items-center justify-between mb-4 px-1">
          <div className="flex items-center gap-1.5" aria-hidden="true">
            {steps.map((_, i) => (
              <div key={i} className={`h-1.5 rounded-full transition-all duration-300 ${i <= step ? 'bg-accent-primary w-8' : 'bg-surface-3 w-5'}`} />
            ))}
          </div>
          <p className="text-xs text-text-2">Step {step + 1} of {steps.length}</p>
        </div>

        <form
          noValidate
          onSubmit={e => { e.preventDefault(); if (!loading) handleNext(); }}
          className="rounded-2xl border border-border-0 bg-surface-1/90 backdrop-blur-sm shadow-xl p-6 md:p-8"
        >
          {step > 0 && (
            <div className="text-center mb-6">
              <h2 className="text-xl font-bold text-text-0 text-balance">{currentStep.title}</h2>
              {currentStep.lead && <p className="text-sm text-text-2 mt-1.5 text-balance leading-relaxed">{currentStep.lead}</p>}
            </div>
          )}

          <div className="mb-7">{currentStep.content}</div>

          <div className="flex items-center justify-between gap-3">
            {canGoBack ? (
              <Button type="button" variant="ghost" onClick={() => { setStep(step - 1); setErrors({}); }} icon={<ArrowLeft className="w-4 h-4" />}>Back</Button>
            ) : step > 0 ? (
              <div />
            ) : null}
            <Button type="submit" loading={loading} className={step === 0 ? 'w-full' : ''}>
              {step === 0 ? 'Get started' : step === steps.length - 1 ? 'Finish setup' : 'Continue'}
            </Button>
          </div>
        </form>
      </div>
    </div>
  );
}
