<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { modalFocus } from '../../modal-focus';
  import { desktopApi } from '../../desktop-api';
  import { latestRequest } from '../../latest-request';
  import { onDestroy, onMount, tick } from 'svelte';
  import { createDraftGuard } from '../../draft-guard';
  import { goto } from '../../session.svelte';
  import Button from '../Button.svelte';
  import Input from '../Input.svelte';
  import Textarea from '../Textarea.svelte';
  import { t } from '../../i18n/i18n.svelte';

  let vendors = $state<CatalogVendor[]>([]);
  let items = $state<CatalogItem[]>([]);
  let query = $state('');
  let includeArchived = $state(false);
  let error = $state('');
  // Why the open dialog could not be saved.
  let saveError = $state('');
  let saving = $state(false);
  let loading = $state(true);
  let vendor = $state<CatalogVendor | null>(null);
  let item = $state<CatalogItem | null>(null);

  const blankVendor = (): CatalogVendor => ({ id: '', version: 0, name: '', address: '', phone: '', fax: '', email: '', primary_contact: '', notes: '', archived: false, created_at: '', updated_at: '' });
  const blankItem = (): CatalogItem => ({ id: '', version: 0, name: '', sku: '', kind: '', default_unit: '', description: '', archived: false, created_at: '', updated_at: '' });

  const startRequest = latestRequest();

  async function refresh() {
    const isLatest = startRequest();
    loading = true; error = '';
    try {
      const [foundVendors, foundItems] = await Promise.all([
        desktopApi.ListCatalogVendors(query, includeArchived).then((values) => values ?? []),
        desktopApi.ListCatalogItems(query, includeArchived).then((values) => values ?? []),
      ]);
      if (isLatest()) { vendors = foundVendors; items = foundItems; }
    } catch (err) { if (isLatest()) error = String(err); }
    finally { if (isLatest()) loading = false; }
  }
  onMount(() => { void refresh(); });

  // The open supplier or item dialog is a draft: leaving the view or
  // closing the window asks before discarding it.
  const draftGuard = createDraftGuard(
    () => JSON.stringify(vendor ?? item),
    () => (vendor ? saveVendor() : saveItem()),
    () => saveError || (vendor ? 'Supplier name is required.' : 'Item name is required.'),
    () => saving,
  );
  onDestroy(() => draftGuard.close());
  // A save closes the dialog when it ends, so no other may open meanwhile.
  function openVendor(record: CatalogVendor) {
    if (saving) return;
    vendor = record; item = null; draftGuard.arm();
  }
  function openItem(record: CatalogItem) {
    if (saving) return;
    item = record; vendor = null; draftGuard.arm();
  }
  function closeDraft() {
    vendor = null; item = null; saveError = ''; draftGuard.disarm();
  }
  function cancelDraft() {
    if (!saving) closeDraft();
  }

  async function saveVendor(): Promise<boolean> {
    if (!vendor || !vendor.name.trim() || saving) return false;
    saving = true; saveError = '';
    try { await desktopApi.SaveCatalogVendor(vendor); closeDraft(); }
    catch (err) { saveError = t('catalog.saveFailed', { error: String(err) }); return false; } finally { saving = false; }
    await refresh();
    return true;
  }
  async function saveItem(): Promise<boolean> {
    if (!item || !item.name.trim() || saving) return false;
    saving = true; saveError = '';
    try { await desktopApi.SaveCatalogItem(item); closeDraft(); }
    catch (err) { saveError = t('catalog.saveFailed', { error: String(err) }); return false; } finally { saving = false; }
    await refresh();
    return true;
  }

  // A form loses the focus while it is locked. The leave prompt saves
  // without this, since it holds the focus itself.
  let dialog = $state<HTMLElement | null>(null);
  async function submit(save: () => Promise<boolean>) {
    if (await save()) return;
    await tick();
    dialog?.focus();
  }
</script>

<main class="min-h-screen bg-slate-950 text-slate-200 p-6">
  <header class="mx-auto max-w-6xl flex items-center justify-between gap-4 border-b border-slate-800 pb-4">
    <div><h1 class="text-lg font-bold text-slate-50">Reusable suppliers &amp; items</h1><p class="mt-1 text-sm text-slate-400">Private to this signed-in user. Changes apply to future project selections; posted ledger history remains unchanged.</p></div>
    <div class="shrink-0"><Button variant="nav" onclick={() => goto('dashboard')}>← Dashboard</Button></div>
  </header>
  <section class="mx-auto max-w-6xl py-6 space-y-4">
    <div class="flex flex-wrap gap-3 items-end">
      <label class="flex-1 min-w-60 text-xs text-slate-400">Search suppliers, contacts, items, or SKU<input bind:value={query} autocapitalize="none" autocorrect="off" spellcheck="false" onkeydown={(event) => event.key === 'Enter' && void refresh()} class="mt-1 block w-full rounded border border-slate-700 bg-slate-900 p-2 text-sm text-slate-100" /></label>
      <label class="flex items-center gap-2 text-xs text-slate-400"><input type="checkbox" bind:checked={includeArchived} /> Include archived</label>
      <Button variant="secondary" size="sm" onclick={() => void refresh()} disabled={loading}>Search</Button>
      <Button variant="primary" size="sm" onclick={() => openVendor(blankVendor())}>New supplier</Button>
      <Button variant="primary" size="sm" onclick={() => openItem(blankItem())}>New item</Button>
    </div>
    {#if error}<p class="rounded border border-red-800 bg-red-950/30 p-3 text-sm text-red-200" role="alert">{error}</p>{/if}
    {#if loading}<p class="text-sm text-slate-400">Loading reusable catalog…</p>{:else}
      <div class="grid gap-4 lg:grid-cols-2">
        <section class="rounded border border-slate-800 bg-slate-900"><header class="border-b border-slate-800 px-4 py-3"><h2 class="font-semibold text-slate-50">Suppliers</h2></header>{#if vendors.length === 0}<p class="p-4 text-sm text-slate-500">No matching suppliers.</p>{:else}<ul class="divide-y divide-slate-800">{#each vendors as record (record.id)}<li class="p-4"><button class="w-full text-left" onclick={() => openVendor({ ...record })}><span class="font-medium text-slate-100">{record.name}</span>{#if record.archived}<span class="ml-2 text-xs text-amber-300">Archived</span>{/if}<span class="block text-xs text-slate-400">{record.primary_contact}{record.email ? ` · ${record.email}` : ''}{record.phone ? ` · ${record.phone}` : ''}</span></button></li>{/each}</ul>{/if}</section>
        <section class="rounded border border-slate-800 bg-slate-900"><header class="border-b border-slate-800 px-4 py-3"><h2 class="font-semibold text-slate-50">Items, materials &amp; services</h2></header>{#if items.length === 0}<p class="p-4 text-sm text-slate-500">No matching items.</p>{:else}<ul class="divide-y divide-slate-800">{#each items as record (record.id)}<li class="p-4"><button class="w-full text-left" onclick={() => openItem({ ...record })}><span class="font-medium text-slate-100">{record.name}</span>{#if record.archived}<span class="ml-2 text-xs text-amber-300">Archived</span>{/if}<span class="block text-xs text-slate-400">{record.sku}{record.kind ? ` · ${record.kind}` : ''}{record.default_unit ? ` · ${record.default_unit}` : ''}</span></button></li>{/each}</ul>{/if}</section>
      </div>
    {/if}
  </section>
</main>

{#if vendor}
  <div class="fixed inset-0 z-40 flex items-center justify-center bg-black/60 p-4" role="dialog" aria-modal="true" aria-labelledby="catalog-vendor-title" tabindex="-1" bind:this={dialog} use:modalFocus={{ onEscape: cancelDraft }}><form inert={saving} class="flex max-h-full w-full max-w-2xl flex-col rounded-xl border border-slate-700 bg-slate-900" onsubmit={(event) => { event.preventDefault(); void submit(saveVendor); }}><header class="flex items-center justify-between border-b border-slate-800 px-5 py-3"><h2 id="catalog-vendor-title" class="font-semibold">{vendor.id ? 'Edit supplier' : 'New supplier'}</h2><button type="button" onclick={cancelDraft} aria-label={t('common.close')} title={t('common.close')} class="px-2 text-slate-400 hover:text-slate-100">×</button></header><div class="grid min-h-0 gap-3 overflow-y-auto p-5 md:grid-cols-2"><label>Name<Input bind:value={vendor.name} required /></label><label>Primary contact<Input bind:value={vendor.primary_contact} /></label><label class="md:col-span-2">Address<Textarea bind:value={vendor.address} rows={2} /></label><label>Phone<Input bind:value={vendor.phone} /></label><label>Fax<Input bind:value={vendor.fax} /></label><label>Email<Input type="email" bind:value={vendor.email} /></label><label class="flex items-end gap-2"><input type="checkbox" bind:checked={vendor.archived} /> Archive supplier</label><label class="md:col-span-2">Notes<Textarea bind:value={vendor.notes} rows={3} /></label></div>{#if saveError}<p class="px-5 pb-3 text-xs text-red-400" role="alert">{saveError}</p>{/if}<footer class="flex justify-end gap-2 border-t border-slate-800 px-5 py-3"><Button variant="secondary" size="sm" onclick={cancelDraft}>Cancel</Button><Button variant="primary" size="sm" onclick={() => void submit(saveVendor)} disabled={saving || !vendor.name.trim()}>{saving ? 'Saving…' : 'Save supplier'}</Button></footer></form></div>
{/if}
{#if item}
  <div class="fixed inset-0 z-40 flex items-center justify-center bg-black/60 p-4" role="dialog" aria-modal="true" aria-labelledby="catalog-item-title" tabindex="-1" bind:this={dialog} use:modalFocus={{ onEscape: cancelDraft }}><form inert={saving} class="flex max-h-full w-full max-w-2xl flex-col rounded-xl border border-slate-700 bg-slate-900" onsubmit={(event) => { event.preventDefault(); void submit(saveItem); }}><header class="flex items-center justify-between border-b border-slate-800 px-5 py-3"><h2 id="catalog-item-title" class="font-semibold">{item.id ? 'Edit item' : 'New item'}</h2><button type="button" onclick={cancelDraft} aria-label={t('common.close')} title={t('common.close')} class="px-2 text-slate-400 hover:text-slate-100">×</button></header><div class="grid min-h-0 gap-3 overflow-y-auto p-5 md:grid-cols-2"><label>Name<Input bind:value={item.name} required /></label><label>SKU<Input bind:value={item.sku} autocapitalize="none" autocorrect="off" spellcheck="false" /></label><label>Kind<Input bind:value={item.kind} placeholder="Material, product, or service" /></label><label>Default unit<Input bind:value={item.default_unit} autocapitalize="none" autocorrect="off" spellcheck="false" placeholder="each, hour, bag" /></label><label class="md:col-span-2">Description<Textarea bind:value={item.description} rows={3} /></label><label class="flex items-center gap-2"><input type="checkbox" bind:checked={item.archived} /> Archive item</label></div>{#if saveError}<p class="px-5 pb-3 text-xs text-red-400" role="alert">{saveError}</p>{/if}<footer class="flex justify-end gap-2 border-t border-slate-800 px-5 py-3"><Button variant="secondary" size="sm" onclick={cancelDraft}>Cancel</Button><Button variant="primary" size="sm" onclick={() => void submit(saveItem)} disabled={saving || !item.name.trim()}>{saving ? 'Saving…' : 'Save item'}</Button></footer></form></div>
{/if}
