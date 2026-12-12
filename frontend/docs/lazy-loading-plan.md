# Lazy-Loading Strategy for High-Resolution Images

## Problem
High-resolution photos (e.g., 20MP+) can be several MBs each. Loading them in a masonry grid of 50+ items will cause:
1. Excessive network usage.
2. Slow "Time to Interactive" (TTI).
3. Browser memory exhaustion.

## Solution: The Three-Layer Approach

### Layer 1: The "Blur-up" (LQIP)
- **Mechanism:** When a user fetches a media record, the backend/API provides a tiny (approx. 30x30px) Base64 encoded thumbnail.
- **UI:** This is rendered immediately as a `background-image` or a blurred `<img>` while the high-res version loads.

### Layer 2: Intersection Observer Loading
- **Component:** `LazyImage.tsx`
- **Logic:** 
    - Use a `ref` to track the image element.
    - Use the `IntersectionObserver` API to detect when the element enters the viewport.
    - Only then set the `src` attribute to the actual high-res URL.
- **Priority:** Use `loading="lazy"` as a native fallback, but JS-controlled loading allows for better "blur-to-clear" transitions.

### Layer 3: Adaptive Loading
- **Dynamic Queries:** The `src` URL will include parameters like `?w=800&q=75` (Width/Quality).
- **Network Awareness:** Using the `navigator.connection` API to detect low-bandwidth connections and cap the max width of loaded images.

## Implementation Pseudo-code

```typescript
// frontend/src/components/LazyImage.tsx
import { useState, useEffect, useRef } from 'react';

export const LazyImage = ({ src, placeholder, alt }) => {
  const [isLoaded, setIsLoaded] = useState(false);
  const [isInView, setIsInView] = useState(false);
  const imgRef = useRef(null);

  useEffect(() => {
    const observer = new IntersectionObserver(([entry]) => {
      if (entry.isIntersecting) {
        setIsInView(true);
        observer.disconnect();
      }
    }, { rootMargin: '200px' }); // Pre-load slightly before entering view

    if (imgRef.current) observer.observe(imgRef.current);
    return () => observer.disconnect();
  }, []);

  return (
    <div className="relative overflow-hidden">
      <img
        ref={imgRef}
        src={isInView ? src : placeholder}
        alt={alt}
        onLoad={() => setIsLoaded(true)}
        className={`transition-opacity duration-500 ${isLoaded ? 'opacity-100' : 'opacity-0'}`}
      />
    </div>
  );
};
```
