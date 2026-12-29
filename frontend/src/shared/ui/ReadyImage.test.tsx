import { fireEvent, render } from '@testing-library/react';
import { it, expect, vi } from 'vitest';
import { ReadyImage } from './ReadyImage';

it('показывает только загруженное фото и сбрасывает видимость при смене адреса', () => {
  const error = vi.fn();
  const { container, rerender } = render(<ReadyImage alt="" src="/one.jpg" />);
  const first = container.querySelector('img')!;
  expect(first.style.opacity).toBe('0');
  fireEvent.load(first);
  expect(first.style.opacity).toBe('');
  rerender(<ReadyImage alt="" src="/two.jpg" onError={error} />);
  const second = container.querySelector('img')!;
  expect(second.style.opacity).toBe('0');
  fireEvent.error(second);
  expect(error).toHaveBeenCalledOnce();
  expect(second.style.opacity).toBe('0');
});
