<script setup lang="ts">
const contact = defineModel<{ whatsapp: string, email: string, address: string }>({ required: true })
defineProps<{ disabled?: boolean }>()
</script>

<template>
  <fieldset :disabled="disabled">
    <legend>Kontak pelanggan (opsional)</legend>
    <p class="muted">Hanya petugas yang boleh mengelola data usaha yang dapat melihat kontak.</p>
    <div class="contact-grid">
      <label class="field">Nomor WhatsApp
        <input v-model="contact.whatsapp" type="tel" maxlength="32" autocomplete="off" placeholder="Contoh 0812 3456 7890">
      </label>
      <label class="field">Email pelanggan
        <input v-model="contact.email" type="email" maxlength="254" autocomplete="off" placeholder="nama@contoh.id">
      </label>
      <label class="field">Alamat pelanggan
        <textarea v-model="contact.address" rows="2" maxlength="500" autocomplete="off" />
      </label>
    </div>
  </fieldset>
</template>

<style scoped>
fieldset { border: 0; min-width: 0; max-width: 42rem; padding: 0; margin: 1rem 0; }
legend { font-weight: 600; padding: 0; }
.contact-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); column-gap: 1rem; }
.field { min-width: 0; display: grid; gap: .35rem; }
.field:last-child { grid-column: 1 / -1; }
</style>
