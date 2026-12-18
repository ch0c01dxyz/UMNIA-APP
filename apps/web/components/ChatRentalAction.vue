<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'
import { allocationLabel, paymentAllocation, rentalActionTitles, wibInput } from '~/lib/chatRental'

const props = defineProps<{ workspace: string, proposal: {kind: string, fields: Record<string,string>} }>()
const emit = defineEmits<{saved:[message:string]}>()
const session = useNuxtApp().$session
const route = useRoute()
const kind = computed(() => props.proposal.kind)
const title = computed(() => rentalActionTitles[kind.value])
const base = computed(() => '/api/workspaces/'+props.workspace)
const paths = {customer:'customers', item:'catalog/items', contract:'rental/contracts', asset:'assets'}
type Pick = keyof typeof paths
interface Row {id:string, workspace_id:string, display_name?:string, sku?:string, name?:string, status?:string, condition?:string, serial?:string, catalog_item_id?:string, customer_name?:string, catalog_label?:string, starts_at?:string, ends_at?:string}
interface Payment {id:string, rental_contract_id:string, amount_minor:string, currency:string, method:string, reference:string|null, tendered_minor?:string, excess_action?:string, proposed_at:string}
interface History {customer_deposit_balance_minor?:string, rental_contract_id:string, outstanding_minor:string, currency:string, pending_payment_proposals:Payment[]}
interface Step {path:string, body:Record<string,unknown>, key:string, resultKey?:string, expected?:Record<string,unknown>}
const pickNames:Record<Pick,string> = {customer:'Pelanggan',item:'Barang',contract:'Kontrak sewa',asset:'Unit fisik'}
const rows = reactive<Record<Pick,Row[]>>({customer:[],item:[],contract:[],asset:[]})
const more = reactive<Record<Pick,boolean>>({customer:false,item:false,contract:false,asset:false})
const picks = reactive<Record<Pick,string>>({customer:'',item:'',contract:'',asset:''})
const needed = computed<Pick[]>(() => kind.value === 'rental' ? ['customer','item'] : kind.value === 'handover' ? ['contract','asset'] : ['contract'])
const form = reactive({start:'',end:'',condition:'',amount:'',method:'',reference:'',excess:'',payment:''})
const history = ref<History|null>(null)
const review = ref<{steps:Step[], summary:string[], index:number}|null>(null)
const busy = ref(false), attempted = ref(false), done = ref(false), error = ref('')
const contextBusy = ref(false)
let version = 0, contextVersion = 0
function current(v:number) { return v === version && !!session?.token.value }
onBeforeUnmount(() => { version++; contextVersion++ })
const selectedContract = computed(() => rows.contract.find(r => r.id === picks.contract))
function options(key:Pick) {
  if(key==='item') return rows.item.filter(r=>r.status==='active')
  if(key==='asset') return rows.asset.filter(r=>r.catalog_item_id===selectedContract.value?.catalog_item_id && !['lost','damaged'].includes(r.condition || ''))
  return rows[key]
}
function label(key:Pick, row:Row) {
  if(key==='customer') return row.display_name || row.id
  if(key==='item') return [row.sku,row.name].filter(Boolean).join(' · ')
  if(key==='asset') return row.serial || row.id
  return [row.customer_name,row.catalog_label,wibInput(row.starts_at).replace('T',' ')+' WIB','#'+row.id.slice(0,8)].filter(Boolean).join(' · ')
}
function errorText(e:unknown) {
  if(e instanceof ApiError && e.status===401) redirectToLogin(session,route.fullPath)
  return e instanceof Error ? e.message : 'Permintaan gagal. Silakan coba lagi.'
}
async function page(key:Pick, v:number) {
  const {data}=await apiFetch<{items:Row[]}>(session,base.value+'/'+paths[key]+'?limit=100&offset='+rows[key].length)
  if(!current(v)) return
  if(!Array.isArray(data?.items) || data.items.some(r=>!r || typeof r.id!=='string' || r.workspace_id!==props.workspace)) throw new Error('Daftar usaha tidak dapat diverifikasi.')
  rows[key].push(...data.items)
  more[key]=data.items.length===100
  const candidate=props.proposal.fields[key]
  if(!picks[key] && options(key).some(r=>r.id===candidate)) picks[key]=candidate
}
async function loadNext(key:Pick) {
  if(busy.value) return
  const v=version
  busy.value=true
  try { await page(key,v) } catch(e){if(current(v)) error.value=errorText(e)} finally {if(current(v)) busy.value=false}
}
async function initialize() {
  const v=++version
  ++contextVersion
  for(const key of Object.keys(paths) as Pick[]) {rows[key]=[]; more[key]=false; picks[key]=''}
  const f=props.proposal.fields
  Object.assign(form,{start:wibInput(f.start),end:wibInput(f.end),condition:f.condition||'',amount:f.amount||'',method:f.method||'',reference:f.reference||'',excess:f.excess||'',payment:''})
  review.value=null; history.value=null; error.value=''; done.value=false; attempted.value=false; contextBusy.value=false
  if(!title.value || !session?.token.value) return
  busy.value=true
  try {
    await Promise.all(needed.value.map(k=>page(k,v)))
  } catch(e){if(current(v)) error.value=errorText(e)} finally {if(current(v)) busy.value=false}
}
watch([()=>props.workspace,()=>props.proposal,()=>session?.token.value],initialize,{immediate:true})
watch(()=>picks.contract, async id=>{
  const ctx=++contextVersion
  const v=version
  picks.asset='';form.payment=''; history.value=null; contextBusy.value=false
  if(!id || !['payment','approve_payment'].includes(kind.value)) return
  contextBusy.value=true; error.value=''
  try {
    const {data}=await apiFetch<History>(session,base.value+'/rental/contracts/'+id+'/payments')
    if(!current(v)||ctx!==contextVersion) return
    if(data.rental_contract_id!==id || !/^\d+$/.test(data.outstanding_minor) || !Array.isArray(data.pending_payment_proposals)) throw new Error('Rincian pembayaran tidak dapat diverifikasi.')
    history.value=data
  } catch(e){if(current(v)&&ctx===contextVersion)error.value=errorText(e)} finally {if(current(v)&&ctx===contextVersion)contextBusy.value=false}
})
const extra = computed(()=>history.value && /^\d+$/.test(form.amount) && BigInt(form.amount)>BigInt(history.value.outstanding_minor))
const payOptions=computed(()=>history.value?.pending_payment_proposals.filter(p=>p.rental_contract_id===picks.contract) || [])
async function prepare() {
  if(busy.value||contextBusy.value||review.value||done.value) return
  busy.value=true; error.value=''
  const v=version
  const summary:string[]=[]
  const steps:Step[]=[]
  const step=(path:string,body:Record<string,unknown>,resultKey?:string,expected?:Record<string,unknown>)=>steps.push({path,body,key:crypto.randomUUID(),resultKey,expected})
  const contract=base.value+'/rental/contracts/'+picks.contract
  try {
    for(const key of needed.value) {
      const row=options(key).find(r=>r.id===picks[key])
      if(!row) throw new Error('Pilih '+pickNames[key].toLowerCase()+' dari daftar workspace.')
      summary.push(pickNames[key]+' · '+label(key,row))
    }
    if(kind.value==='rental'){
      const start=form.start+':00+07:00',end=form.end+':00+07:00'
      if(!Number.isFinite(Date.parse(start))||!Number.isFinite(Date.parse(end))||Date.parse(end)<=Date.parse(start)) throw new Error('Waktu selesai harus sesudah waktu mulai.')
      summary.push('Mulai '+form.start.replace('T',' ')+' WIB','Selesai '+form.end.replace('T',' ')+' WIB')
      step(base.value+'/rental/contracts',{customer_id:picks.customer,catalog_item_id:picks.item,starts_at:start,ends_at:end})
    }else if(kind.value==='return'){
      const {data}=await apiFetch<{status:string, workspace_id:string, rental_contract_id:string}>(session,contract+'/custody')
      if(data.status!=='out'||data.rental_contract_id!==picks.contract||data.workspace_id!==props.workspace) throw new Error('Kontrak ini tidak memiliki unit yang sedang dibawa pelanggan.')
      const outcomes: Record<string,string>={returned:'Utuh',damaged:'Rusak',lost:'Hilang'}
      if(!Object.hasOwn(outcomes,form.condition)) throw new Error('Pilih kondisi unit saat kembali.')
      summary.push('Kondisi · '+outcomes[form.condition])
      step(contract+'/return',{outcome:form.condition},'return_client_request_id')
    }else if(kind.value==='handover'){
      const from=Date.parse(selectedContract.value?.starts_at || '')
      const to=Date.parse(selectedContract.value?.ends_at || '')
      if(!Number.isFinite(from) || !Number.isFinite(to)) throw new Error('Periode sewa belum dapat diverifikasi.')
      const now=Date.now()
      if(now<from || now>=to) throw new Error('Serah terima dapat disimpan selama periode sewa. Periksa waktu mulai dan selesai kontrak.')
      const {data:agreed}=await apiFetch<{workspace_id:string,rental_contract_id:string}>(session,contract+'/agreed-price')
      if(agreed.workspace_id!==props.workspace || agreed.rental_contract_id!==picks.contract)throw new Error('Pastikan harga sewa sudah disepakati.')
      try {
        await apiFetch(session,contract+'/custody')
        throw new Error('Serah terima kontrak ini sudah tercatat.')
      }catch(e){ if(!(e instanceof ApiError && e.status===404 && e.message==='custody tidak ditemukan'))throw e }
      let holdId=''
      for(let offset=0;current(v);offset+=100){
        const {data}=await apiFetch<{items:{workspace_id:string,draft_id:string,asset_id:string,status:string,id:string}[]}>(session,base.value+'/rental/holds?limit=100&offset='+offset)
        holdId=data.items.find(h=>h.workspace_id===props.workspace&&h.draft_id===picks.contract&&h.asset_id===picks.asset&&h.status==='held')?.id||''
        if(holdId||data.items.length<100)break
      }
      if(!current(v)) return
      if(!holdId){ summary.push('Unit akan dipesan untuk periode sewa sebelum diserahkan.');step(contract+'/holds',{asset_id:picks.asset}) }
      step(contract+'/handover',{asset_id:picks.asset,hold_id:holdId})
    }else if(kind.value==='payment'){
      const h=history.value
      if(!h)throw new Error('Pilih kontrak dengan tagihan yang sudah tersedia.')
      if (form.method === 'deposit' && (h.currency !== 'IDR' || !/^\d+$/.test(form.amount) || BigInt(form.amount) > BigInt(h.customer_deposit_balance_minor ?? '0'))) throw new Error('Periksa nominal dan saldo deposit pelanggan.')
      const allocation=paymentAllocation(form.amount,h.outstanding_minor,form.method,form.excess)
      const reference=form.reference.trim()||null
      if(reference && [...reference].length>128)throw new Error('Referensi maksimal 128 karakter.')
      const body={...allocation,currency:h.currency,method:form.method,reference}
      summary.push(allocationLabel(body),'Pembayaran tercatat sebagai usulan sampai dikonfirmasi Pemilik.')
      step(contract+'/payment-proposals',body,undefined,{...body,tendered_minor:body.tendered_minor,excess_action:body.excess_action})
    }else if(kind.value==='approve_payment'){
      const p=payOptions.value.find(p=>p.id===form.payment)
      if(!p)throw new Error('Pilih usulan pembayaran yang ingin dikonfirmasi.')
      summary.push(allocationLabel(p),'Konfirmasi akan mencatat penerimaan pada transaksi sewa.')
      step(contract+'/payment-proposals/'+p.id+'/approvals',{},undefined,{
        proposal_id:p.id,amount_minor:p.amount_minor,currency:p.currency,method:p.method,reference:p.reference,
        tendered_minor:p.tendered_minor,excess_action:p.excess_action
      })
    }else {throw new Error('Tindakan tidak tersedia.')}
    if(current(v))review.value={steps,summary,index:0}
  }catch(e){if(current(v))error.value=errorText(e)}finally{if(current(v))busy.value=false}
}

async function save(){
  const request=review.value
  if(!request||busy.value||done.value) return
  const v=version
  busy.value=true; attempted.value=true; error.value=''
  try {
    while(request.index<request.steps.length && current(v)){
      const s=request.steps[request.index]!
      const {data,status}=await apiFetch<Record<string,string>>(session,s.path,{method:'POST',body:s.body,idempotencyKey:s.key})
      if(!current(v))return
      if(![200,201].includes(status)||!data?.id||data[s.resultKey || 'client_request_id']!==s.key) throw new Error('Hasil belum dapat dipastikan. Coba kembali dengan data yang sama.')
      if (kind.value==='rental' && (data.workspace_id!==props.workspace || data.customer_id!==s.body.customer_id || data.catalog_item_id!==s.body.catalog_item_id)) throw new Error('Data sewa yang tersimpan belum terverifikasi.')
      if (['return','handover','payment','approve_payment'].includes(kind.value) && !s.path.endsWith('/holds') && data.rental_contract_id!==picks.contract) throw new Error('Kontrak pada hasil simpan belum terverifikasi.')
      if (s.path.endsWith('/handover') && (data.asset_id!==s.body.asset_id || data.hold_id!==s.body.hold_id)) throw new Error('Unit yang diserahkan belum terverifikasi.')
      if (s.path.endsWith('/approvals') && data.proposal_id!==form.payment) throw new Error('Usulan yang dikonfirmasi belum terverifikasi.')
      if(s.expected && Object.entries(s.expected).some(([key,value])=>data[key]!==value)) throw new Error('Rincian pembayaran pada hasil simpan belum sesuai dengan tinjauan. Periksa riwayat pembayaran.')
      if(s.path.endsWith('/holds')){
        if(data.status!=='held'||data.workspace_id!==props.workspace||data.asset_id!==picks.asset||data.draft_id!==picks.contract) throw new Error('Pemesanan unit sudah berubah. Periksa halaman Serah terima.')
        request.steps[request.index+1]!.body.hold_id=data.id
      }
      request.index++
    }
    if(current(v)){done.value=true;emit('saved',title.value+' berhasil.')}
  }catch(e){
    if(!current(v)) return
    error.value=(request.index?'Unit sudah dipesan. ':'')+errorText(e)
    if(e instanceof ApiError && [400,403,404,409,422].includes(e.status) && request.index===0){attempted.value=false;review.value=null}
  }finally{if(current(v))busy.value=false}
}
</script>
<template>
  <section v-if="title" class="card rental-action">
    <h3>{{ title }}</h3>
    <p v-if="done" role="status">Tersimpan.</p>
    <template v-else>
      <form v-if="!review" @submit.prevent="prepare">
        <fieldset :disabled="busy || contextBusy">
          <div v-for="key in needed" :key="key" class="field">
            <label>{{ pickNames[key] }}<select v-model="picks[key]" :aria-label="pickNames[key]" required>
              <option value="">Pilih {{ pickNames[key].toLowerCase() }}</option>
              <option v-for="row in options(key)" :key="row.id" :value="row.id">{{ label(key,row) }}</option>
            </select></label>
            <small v-if="proposal.fields[key] && !picks[key]">Dari percakapan · {{ proposal.fields[key] }}</small>
            <button v-if="more[key]" type="button" class="btn btn-secondary" @click="loadNext(key)">Muat lebih banyak {{ pickNames[key].toLowerCase() }}</button>
          </div>
          <template v-if="kind==='rental'">
            <label class="field">Mulai sewa (WIB)<input v-model="form.start" type="datetime-local" required></label>
            <label class="field">Selesai sewa (WIB)<input v-model="form.end" type="datetime-local" required></label>
          </template>
          <label v-if="kind==='return'" class="field">Kondisi unit<select v-model="form.condition" required><option value="">Pilih kondisi</option><option value="returned">Utuh</option><option value="damaged">Rusak</option><option value="lost">Hilang</option></select></label>
          <template v-if="kind==='payment'">
            <p v-if="history">Sisa tagihan <strong>{{ formatRateAmount(history.outstanding_minor,history.currency) }}</strong></p>
            <label class="field">{{ form.method === 'deposit' ? 'Jumlah deposit yang dipakai' : 'Jumlah diterima' }} {{ history?.currency || '' }}<input v-model="form.amount" inputmode="numeric" required></label>
            <label class="field">Cara pembayaran<select v-model="form.method" required><option value="">Pilih cara pembayaran</option><option value="cash">Tunai</option><option value="transfer">Transfer</option><option v-if="history?.currency === 'IDR'" value="deposit">Saldo deposit</option></select></label>
            <p v-if="form.method === 'deposit'">Saldo tersedia {{ formatRateAmount(history?.customer_deposit_balance_minor ?? '0', 'IDR') }}. Saldo dipotong setelah persetujuan Pemilik.</p>
            <label v-if="extra && form.method==='cash'" class="field">Kelebihan tunai<select v-model="form.excess" required><option value="">Pilih tujuan</option><option value="change">Kembalian</option><option value="deposit">Deposit pelanggan</option></select></label>
            <p v-if="extra && form.method==='transfer'">Kelebihan transfer masuk ke deposit pelanggan.</p>
            <label class="field">Referensi (opsional)<input v-model="form.reference"></label>
          </template>
          <label v-if="kind==='approve_payment'" class="field">Usulan pembayaran<select v-model="form.payment" required><option value="">Pilih usulan</option><option v-for="p in payOptions" :key="p.id" :value="p.id">{{ allocationLabel(p) }} · {{ wibInput(p.proposed_at).replace('T',' ') }} WIB · #{{ p.id.slice(0,8) }}</option></select><small v-if="history && !payOptions.length">Belum ada usulan yang menunggu persetujuan.</small></label>
          <button class="btn" type="submit">Tinjau tindakan</button>
        </fieldset>
      </form>
      <div v-else>
        <ul><li v-for="s in review.summary" :key="s">{{ s }}</li></ul>
        <button v-if="!attempted" class="btn btn-secondary" type="button" @click="review=null">Ubah data</button>
        <button class="btn" type="button" :disabled="busy" @click="save">{{ busy ? 'Menyimpan…' : attempted ? 'Coba lagi dengan data yang sama' : 'Simpan' }}</button>
      </div>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
      <button v-if="error && !review" type="button" class="btn btn-secondary" @click="initialize">Muat ulang pilihan</button>
      <NuxtLink v-if="error && picks.contract && (kind==='return'||kind==='handover')" :to="'/workspaces/'+workspace+'/rental-custody/'+picks.contract">Buka serah terima dan rincian komponen</NuxtLink>
    </template>
  </section>
</template>
<style scoped>
.rental-action fieldset { padding: 0; border: 0; min-width: 0; }
.rental-action select { max-width: 100%; }
</style>
