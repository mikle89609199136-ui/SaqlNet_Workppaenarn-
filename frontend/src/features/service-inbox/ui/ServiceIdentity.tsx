import { BadgeCheck } from 'lucide-react';
import { useTranslation } from 'react-i18next';

export function ServiceIdentity() {
  const { t } = useTranslation();
  return (
    <span className="inline-flex min-w-0 items-center gap-1 font-semibold">
      CraneApp
      <BadgeCheck
        role="img"
        aria-label={t('service.verified', 'Официальный аккаунт')}
        className="size-[19px] shrink-0 fill-[#249bea] text-white group-aria-[current=page]:fill-white group-aria-[current=page]:text-brand-fill"
        strokeWidth={2.5}
      />
    </span>
  );
}

export function ServiceAvatar({ className }: { className: string }) {
  return (
    <img
      alt=""
      src="/icons/icon-192.png"
      className={className + ' shrink-0 rounded-full bg-white ring-1 ring-black/5'}
    />
  );
}
