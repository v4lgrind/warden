<template>
  <main class="nf" data-test="not-found">
    <h1>{{ $t('not_found.title') }}</h1>
    <p>{{ $t('not_found.body') }}</p>
    <RouterLink to="/" class="back">{{ $t('coming_soon.back') }}</RouterLink>
  </main>
</template>

<style scoped>
.nf {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--s-3);
  max-width: 640px;
  margin: var(--s-8) auto;
  padding: var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
h1 {
  font-size: var(--fs-2xl);
  font-weight: 800;
}
p {
  color: var(--ink-2);
  font-size: var(--fs-lg);
}
.back {
  margin-top: var(--s-2);
  font-weight: 700;
}
@media (max-width: 719px) {
  .nf {
    margin: var(--s-4) var(--s-5);
  }
}
</style>
