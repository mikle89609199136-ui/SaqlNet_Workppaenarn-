import { useLocation, useNavigate } from 'react-router-dom';
import { ROUTES } from '@/shared/config/routes';

// Ссылка на профиль открывается напрямую. Сам запрос поиска остаётся в памяти.
export function useServiceView() {
  const location = useLocation();
  const navigate = useNavigate();
  const params = new URLSearchParams(location.search);
  const profile = params.get('profile') === '1';
  const search = params.get('search') === '1' && !profile;
  const open = (view: 'profile' | 'search') =>
    navigate(ROUTES.SERVICE + '?' + view + '=1', {
      replace: profile || search,
      state: { fromThread: (!profile && !search) || location.state?.fromThread === true },
    });
  const close = () =>
    location.state?.fromThread ? navigate(-1) : navigate(ROUTES.SERVICE, { replace: true });
  const jump = (notice: string) => navigate(ROUTES.SERVICE, { replace: true, state: { notice } });
  return { profile, search, open, close, jump };
}
