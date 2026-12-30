export interface CountryCode {
  iso: string;
  flag: string;
  name: string;
  dial: string;
}

export const COUNTRY_CODES: CountryCode[] = [
  { iso: 'IN', flag: '🇮🇳', name: 'India', dial: '+91' },
  { iso: 'US', flag: '🇺🇸', name: 'United States / Canada', dial: '+1' },
  { iso: 'GB', flag: '🇬🇧', name: 'United Kingdom', dial: '+44' },
  { iso: 'AE', flag: '🇦🇪', name: 'UAE', dial: '+971' },
  { iso: 'AU', flag: '🇦🇺', name: 'Australia', dial: '+61' },
  { iso: 'DE', flag: '🇩🇪', name: 'Germany', dial: '+49' },
  { iso: 'SG', flag: '🇸🇬', name: 'Singapore', dial: '+65' },
  { iso: 'FR', flag: '🇫🇷', name: 'France', dial: '+33' },
  { iso: 'NL', flag: '🇳🇱', name: 'Netherlands', dial: '+31' },
  { iso: 'JP', flag: '🇯🇵', name: 'Japan', dial: '+81' },
  { iso: 'BR', flag: '🇧🇷', name: 'Brazil', dial: '+55' },
  { iso: 'ID', flag: '🇮🇩', name: 'Indonesia', dial: '+62' },
  { iso: 'MY', flag: '🇲🇾', name: 'Malaysia', dial: '+60' },
  { iso: 'PK', flag: '🇵🇰', name: 'Pakistan', dial: '+92' },
  { iso: 'BD', flag: '🇧🇩', name: 'Bangladesh', dial: '+880' },
  { iso: 'NP', flag: '🇳🇵', name: 'Nepal', dial: '+977' },
  { iso: 'LK', flag: '🇱🇰', name: 'Sri Lanka', dial: '+94' },
  { iso: 'SA', flag: '🇸🇦', name: 'Saudi Arabia', dial: '+966' },
  { iso: 'ZA', flag: '🇿🇦', name: 'South Africa', dial: '+27' },
  { iso: 'RU', flag: '🇷🇺', name: 'Russia', dial: '+7' },
];

export function composeE164Phone(dialCode: string, localInput: string): string {
  const trimmed = localInput.trim();
  if (trimmed.startsWith('+')) {
    return '+' + trimmed.slice(1).replace(/\D/g, '');
  }
  const digits = trimmed.replace(/\D/g, '');
  return digits ? `${dialCode}${digits}` : '';
}
