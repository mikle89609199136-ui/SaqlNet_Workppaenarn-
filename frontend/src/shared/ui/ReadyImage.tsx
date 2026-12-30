import { cn } from '@/shared/lib';
import { useState, type ImgHTMLAttributes } from 'react';

// Браузер заранее вычисляет размеры, но промежуточные кадры скрыты.
// При смене адреса новое фото не наследует готовность предыдущего.
export function ReadyImage(props: ImgHTMLAttributes<HTMLImageElement>) {
  return <Frame key={props.src} {...props} />;
}

function Frame({ onLoad, className, ...props }: ImgHTMLAttributes<HTMLImageElement>) {
  const [ready, setReady] = useState(false);
  return (
    <img
      decoding="async"
      {...props}
      data-ready={ready}
      className={cn('data-[ready=false]:opacity-0', className)}
      onLoad={(event) => {
        setReady(true);
        onLoad?.(event);
      }}
    />
  );
}
