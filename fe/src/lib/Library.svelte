<script lang="ts">
 import Popup from '$lib/Popup.svelte';
 import Combobox from '$lib/Combobox.svelte';
 import ShareDialog from '$lib/ShareDialog.svelte';
 import { onMount, untrack } from 'svelte';
 import { online } from '$lib/network';
 import {auth,refreshAuth} from '$lib/auth';
 import {createLibraryLoader} from '$lib/library-loader';
 import Icon from './Icon.svelte';
 const uid=$props.id();
 const importFormId=uid+'-import',manageFormId=uid+'-manage';
 let shareMessage=$state('');
 let sharing=$state<Item|null>(null);
 let scope=$state('mine');
 let managing=$state<Item|null>(null),manageTitle=$state(''),manageError=$state('');
 let saving=$state(false);
 type RegenerationDraft={mode:'text'|'pdf';text:string;spec:{title:string;language:string;filename:string;turns:PdfTurn[];voices:Record<'woman'|'man'|'narrator',string>;speed:number;gap:number;skipSymbols:boolean}};
 let regenerationDraft=$state<RegenerationDraft|null>(null),regenerationLoading=$state(false),regenerationMessage=$state(''),regenerationTitle=$state('');
 async function manage(item:Item){
  managing=item;manageTitle=item.title;manageError='';regenerationDraft=null;regenerationMessage='';regenerationLoading=true;
  try{const r=await fetch(`/api/recordings/${encodeURIComponent(item.recordingId)}/audio-source`,{cache:'no-store'});if(!r.ok)throw new Error(await r.text());const draft=await r.json();if(managing?.recordingId===item.recordingId)regenerationDraft=draft}
  catch(e){if(managing?.recordingId===item.recordingId)regenerationMessage=e instanceof Error?e.message:'Không tải được nội dung để tạo lại audio.'}
  finally{if(managing?.recordingId===item.recordingId)regenerationLoading=false}
 }
 async function regenerateAudio(){
  if(!managing||!regenerationDraft)return;
  const draft=regenerationDraft,spec=draft.spec;regenerationTitle=managing.title;
  title=Array.from(manageTitle.trim()||spec.title).slice(0,185).join('')+' · Tạo lại';autoTitle=title;
  source=draft.mode;pdfLanguage=spec.language;
  const defaults=spec.language==='vi'?{woman:'vi_ngoc_huyen',man:'vi_thien_tam_duc',narrator:'vi_thien_tam_duc'}:{woman:'bf_emma',man:'bm_george',narrator:'bf_emma'};
  pdfVoices={...defaults,...spec.voices};pdfSpeed=spec.speed;pdfGap=spec.gap;pdfPreviewId='';pdfFailed=false;pdfLoading=false;pdfReviewPage=0;message='';clearSpeechSample();
  pdfTurns=draft.mode==='pdf'?spec.turns:[];pdfFilename=spec.filename||'';pdfThumbnail='';
  textContent=draft.text;textOriginal=draft.text;textFilename=spec.filename||'';textTurns=[];checkedText='';skipSymbols=spec.skipSymbols??true;
  managing=null;importOpen=true;
  if(source==='text')await checkText();
 }
 async function saveItem(){if(!managing||saving)return;saving=true;manageError='';try{const r=await fetch(`/api/recordings/${managing.recordingId}`,{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify({title:manageTitle})});if(!r.ok)throw new Error(await r.text());managing.title=manageTitle.trim();managing=null}catch(e){manageError=e instanceof Error?e.message:'Không lưu được bài'}finally{saving=false}}
 async function restoreItem(item:Item){const r=await fetch(`/api/recordings/${item.recordingId}/restore`,{method:'POST'});if(r.ok)location.reload();else shareMessage=await r.text()}
 async function deleteItem(){if(!managing||!confirm(`Xóa bài “${managing.title}”? Audio vẫn được giữ để khôi phục.`))return;const r=await fetch(`/api/recordings/${managing.recordingId}`,{method:'DELETE'});if(!r.ok){manageError=await r.text();return}location.reload()}
 function shareItem(item:Item){sharing=item}
 type Item = {recordingId:string;title:string;language:string;status:string;progress?:number;thumbnailUrl?:string;durationMs?:number;owned?:boolean;canEdit?:boolean;role?:string;visibility?:string};
 function formatDuration(ms:number){const seconds=Math.round(ms/1000);return seconds>=3600?`${Math.floor(seconds/3600)}:${String(Math.floor(seconds/60)%60).padStart(2,'0')}:${String(seconds%60).padStart(2,'0')}`:`${Math.floor(seconds/60)}:${String(seconds%60).padStart(2,'0')}`}
 type Filter = 'all'|'ready'|'processing'|'failed';
 const filters:{value:Filter;label:string}[]=[{value:'all',label:'Tất cả'},{value:'ready',label:'Sẵn sàng'},{value:'processing',label:'Đang xử lý'},{value:'failed',label:'Cần thử lại'}];
 const statusNames:Record<string,string>={ready:'Sẵn sàng',failed:'Cần thử lại',queued:'Chờ xử lý',transcribing:'Đang xử lý audio',aligning:'Đang căn thời gian',aligned:'Chuẩn bị tạo IPA',phonetics:'Đang tạo IPA',processing:'Đang xử lý'};
 let items=$state<Item[]>([]),loading=$state(true),query=$state(''),filter=$state<Filter>('all');
 let title=$state(''),file=$state<File|null>(null),uploading=$state(false),message=$state(''),listError=$state(''),importOpen=$state(false);
 let fileInput=$state<HTMLInputElement>(),pdfInput=$state<HTMLInputElement>();
 let savedCopy=$state(false);
 let source=$state<'youtube'|'mp3'|'pdf'|'text'>('youtube'),youtubeLink=$state(''),previewLoading=$state(false),previewMessage=$state('');
 type PdfTurn={speaker:'woman'|'man'|'narrator';text:string};
 let pdfTurns=$state<PdfTurn[]>([]),pdfFilename=$state(''),pdfThumbnail=$state(''),pdfLoading=$state(false),pdfSequence=0;
 let pdfVoices=$state({woman:'vi_ngoc_huyen',man:'vi_thien_tam_duc',narrator:'vi_thien_tam_duc'}),pdfSpeed=$state(1),pdfGap=$state(.15);
 let pdfLanguage=$state('vi'),pdfPreviewId=$state(''),pdfProgress=$state(0),pdfStatus=$state('');
 let pdfReviewPage=$state(0),pdfFailed=$state(false);
 let speechTesting=$state(false),speechSample=$state('');
 let textOriginal=$state('');
 let textContent=$state(''),textFilename=$state(''),textLoading=$state(false),textChecking=$state(false);
 let textTurns=$state<PdfTurn[]>([]),checkedText=$state(''),checkedSkip=$state(true),skipSymbols=$state(true),textSkipped=$state(0),textParts=$state(0);
 let textInput=$state<HTMLInputElement>();
 const textCount=$derived(Array.from(textContent).length);
 const textReady=$derived(textTurns.length>0&&checkedText===textContent&&checkedSkip===skipSymbols);
 function clearSpeechSample(){if(speechSample)URL.revokeObjectURL(speechSample);speechSample=''}
 async function selectTextFile(selected:File|undefined){
  if(!selected||uploading||textLoading)return;message='';
  if(!/\.txt$/i.test(selected.name)||!selected.size||selected.size>5_000_000){message='Chọn file .txt UTF-8 không trống, tối đa 5 MB.';return}
  textLoading=true;
  try{
   const content=new TextDecoder('utf-8',{fatal:true}).decode(await selected.arrayBuffer());
   if(Array.from(content).length>1200000||content.includes('\0'))throw new Error('Nội dung tối đa 1.200.000 ký tự, không chứa ký tự NUL.');
   textOriginal=content;textContent=content;textFilename=selected.name;clearSpeechSample();
   if(!title.trim()||title===autoTitle){autoTitle=Array.from(selected.name.replace(/\.txt$/i,'')).slice(0,200).join('');title=autoTitle}
  }catch(e){message=e instanceof TypeError?'File cần được lưu bằng UTF-8.':e instanceof Error?e.message:'Không đọc được file văn bản.'}
  finally{textLoading=false}
 }
 async function checkText(){
  if(textChecking||!textContent.trim())return;const content=textContent,skip=skipSymbols;if(!textOriginal)textOriginal=content;textChecking=true;message='';clearSpeechSample();
  try{const r=await fetch('/api/text/preview',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({text:content,skipSymbols:skip})});if(!r.ok)throw new Error(await r.text());const data=await r.json();textTurns=data.turns;textSkipped=data.skipped;textParts=data.parts;checkedText=content;checkedSkip=skip}
  catch(e){textTurns=[];message=e instanceof Error?e.message:'Không kiểm tra được văn bản.'}finally{textChecking=false}
 }
 const englishVoiceOptions=[{value:'bf_emma',label:'Emma · Nữ · Anh–Anh'},{value:'bf_isabella',label:'Isabella · Nữ · Anh–Anh'},{value:'bm_george',label:'George · Nam · Anh–Anh'},{value:'bm_lewis',label:'Lewis · Nam · Anh–Anh'},{value:'af_heart',label:'Heart · Nữ · Anh–Mỹ'},{value:'am_michael',label:'Michael · Nam · Anh–Mỹ'}];
 const voiceOptions=$derived(pdfLanguage==='vi'?[{value:'vi_thien_tam_duc',label:'Thiền Tâm Đức · Nam · Bắc · Kể chuyện'},{value:'vi_thien_minh',label:'Thiện Minh · Nam · Bắc · Kể chuyện'},{value:'vi_ngoc_huyen',label:'Ngọc Huyền · Nữ · Bắc · Tự nhiên'},{value:'vi_ngoc_linh',label:'Ngọc Linh · Nữ · Bắc · Kể chuyện'},{value:'vi_my_duyen',label:'Mỹ Duyên · Nữ · Nam · Đọc truyện'},{value:'vi_duc_tri',label:'Đức Trí · Nam · Nam · Đọc truyện'},{value:'vi_mai_anh',label:'Mai Anh · Nữ · Bắc · Tin tức'},{value:'vi_hai_dang',label:'Hải Đăng · Nam · Bắc · Tự nhiên'}]:englishVoiceOptions);
 function changePDFLanguage(){pdfTurns=[];pdfFilename='';pdfThumbnail='';pdfPreviewId='';speechSample='';pdfVoices=pdfLanguage==='vi'?{woman:'vi_ngoc_huyen',man:'vi_thien_tam_duc',narrator:'vi_thien_tam_duc'}:{woman:'bf_emma',man:'bm_george',narrator:'bf_emma'}}
 async function testSpeech(){const turns=source==='text'?textTurns:pdfTurns;if(!turns.length)return;speechTesting=true;message='';try{const turn=turns[0];const r=await fetch('/api/pdf/speech-preview',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({language:pdfLanguage,text:turn.text,voice:pdfVoices[turn.speaker],speed:pdfSpeed})});if(!r.ok)throw new Error(await r.text());if(speechSample)URL.revokeObjectURL(speechSample);speechSample=URL.createObjectURL(await r.blob())}catch(e){message=e instanceof Error?e.message:'Không tạo được giọng thử'}finally{speechTesting=false}}
 const pdfSpeakers=$derived([...new Set(pdfTurns.map(turn=>turn.speaker))]);
 const pdfValid=$derived(pdfTurns.length>0&&pdfTurns.length<=20000&&pdfTurns.every(turn=>turn.text.trim().length>0&&Array.from(turn.text).length<=4000)&&pdfTurns.reduce((n,t)=>n+Array.from(t.text).length,0)<=1200000);
 const importDisabled=$derived(textLoading||textChecking||speechTesting||!title.trim()||uploading||!$online||pdfLoading||(source==='text'?!textReady:source==='pdf'?!pdfValid:source==='mp3'?!file:!youtubeLink.trim()));
 async function previewPDF(selected:File|undefined){
  if(!selected||uploading||pdfLoading)return;
  const sequence=++pdfSequence;pdfFailed=false;pdfReviewPage=0;pdfTurns=[];pdfFilename='';pdfThumbnail='';message='';
  if(!/\.pdf$/i.test(selected.name)||!selected.size||selected.size>200_000_000){message='Chọn file PDF tối đa 200 MB.';return}
  pdfLoading=true;
  try{
   const body=new FormData();body.set('pdf',selected);body.set('language',pdfLanguage);pdfProgress=0;pdfStatus='Đang tải PDF…';
   const response=await fetch('/api/pdf/preview',{method:'POST',body});
   if(!response.ok)throw new Error(await response.text());
   const created=await response.json();await readPDFPreview(created.previewId,sequence);
  }catch(error){if(sequence===pdfSequence)message=error instanceof Error?error.message:'Không đọc được PDF.'}
  finally{if(sequence===pdfSequence)pdfLoading=false}
 }

 async function readPDFPreview(id:string,sequence:number){
  pdfPreviewId=id;
  while(sequence===pdfSequence){
   const poll=await fetch(`/api/pdf/previews/${encodeURIComponent(id)}`);if(!poll.ok)throw new Error(await poll.text());
   const data=await poll.json();pdfProgress=data.progress;pdfStatus=data.message||'Chờ đọc PDF…';
   if(data.status==='failed'){pdfFailed=true;throw new Error(data.message)}
   if(data.status==='ready'){
    if(pdfLanguage!==data.language){pdfLanguage=data.language;changePDFLanguage();pdfPreviewId=id}
    pdfFailed=false;pdfReviewPage=0;pdfTurns=data.turns;pdfFilename=data.filename;pdfThumbnail=data.thumbnail||'';
    if(!title.trim()||title===autoTitle){autoTitle=Array.from(data.title as string).slice(0,200).join('');title=autoTitle}
    return;
   }
   await new Promise(resolve=>setTimeout(resolve,1500));
  }
 }
 async function retryPDF(){
  pdfLoading=true;message='';pdfFailed=false;
  try{const r=await fetch(`/api/pdf/previews/${encodeURIComponent(pdfPreviewId)}/retry`,{method:'POST'});if(!r.ok)throw new Error(await r.text());await readPDFPreview(pdfPreviewId,++pdfSequence)}
  catch(e){pdfFailed=true;message=e instanceof Error?e.message:'Không thử lại được PDF'}finally{pdfLoading=false}
 }
 async function openImport(){
  message='';regenerationTitle='';importOpen=true;if(source==='text'||pdfLoading||pdfTurns.length)return;
  try{let id=pdfPreviewId;if(!id){const r=await fetch('/api/pdf/previews/latest');if(!r.ok)return;id=(await r.json()).previewId}source='pdf';pdfLoading=true;pdfProgress=0;pdfStatus='Đang khôi phục PDF…';await readPDFPreview(id,++pdfSequence)}
  catch(e){message=e instanceof Error?e.message:'Không khôi phục được PDF'}finally{pdfLoading=false}
 }
 let previewSequence=0;
 $effect(()=>{
  const link=youtubeLink.trim();const mode=source;const sequence=++previewSequence;
  previewMessage='';previewLoading=false;
  if(mode!=='youtube'||!link)return;
  const controller=new AbortController();previewLoading=true;
  const titleBefore=untrack(()=>title);
  const timer=setTimeout(async()=>{
   try{const r=await fetch('/api/youtube/preview',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({url:link}),signal:controller.signal});if(!r.ok)throw new Error(await r.text());const data=await r.json();if(sequence===previewSequence&&title===titleBefore){title=data.title;autoTitle=data.title}}
   catch(e){if(sequence===previewSequence&&!controller.signal.aborted)previewMessage=e instanceof Error?e.message:'Không lấy được tên video.'}
   finally{if(sequence===previewSequence)previewLoading=false}
  },500);
  return()=>{clearTimeout(timer);controller.abort()};
 });
 let dragging=$state(false),autoTitle='';let dragDepth=0;
 function selectFiles(files:File[]){
  if(uploading||source!=='mp3')return;
  message='';
  if(files.length!==1){clearFile();message='Vui lòng chọn một file MP3 mỗi lần.';return}
  const selected=files[0];
  if(!/\.mp3$/i.test(selected.name)){clearFile();message='Chỉ nhận file có định dạng .mp3.';return}
  if(selected.size===0){clearFile();message='File MP3 đang trống. Hãy chọn file khác.';return}
  if(selected.size>200_000_000){clearFile();message='File MP3 vượt quá 200 MB. Hãy chọn file nhỏ hơn.';return}
  file=selected;
  if(!title.trim()||title===autoTitle){autoTitle=Array.from(selected.name.replace(/\.mp3$/i,'').trim()).slice(0,200).join('')||'Bài kinh mới';title=autoTitle}
 }
 function clearFile(){file=null;if(fileInput)fileInput.value='';if(title===autoTitle)title='';autoTitle='';message=''}
 function selectPDFs(files:File[]){if(uploading||pdfLoading||source!=='pdf')return;if(files.length!==1){message='Vui lòng chọn một file PDF mỗi lần.';return}void previewPDF(files[0])}
 function dragOver(event:DragEvent){event.preventDefault();if(event.dataTransfer)event.dataTransfer.dropEffect=uploading||pdfLoading||source==='youtube'?'none':'copy'}
 function dragEnter(event:DragEvent){if(!uploading&&!pdfLoading&&source!=='youtube'&&event.dataTransfer?.types.includes('Files')){event.preventDefault();dragDepth++;dragging=true}}
 function dragLeave(){dragDepth=Math.max(0,dragDepth-1);if(dragDepth===0)dragging=false}
 function dropFile(event:DragEvent){event.preventDefault();dragDepth=0;dragging=false;if(event.dataTransfer?.types.includes('Files')){const files=Array.from(event.dataTransfer.files);if(source==='text'){if(files.length===1)void selectTextFile(files[0]);else message='Vui lòng chọn một file TXT mỗi lần.'}else if(source==='pdf')selectPDFs(files);else selectFiles(files)}}

 const normalizedQuery=$derived(query.trim().normalize('NFD').replace(/[\u0300-\u036f]/g,'').replace(/đ/gi,'d').toLocaleLowerCase('vi'));
 const visible=$derived(items.filter(item=>{
  const name=item.title.normalize('NFD').replace(/[\u0300-\u036f]/g,'').replace(/đ/gi,'d').toLocaleLowerCase('vi');
  const matchesStatus=filter==='all'||(filter==='processing'?!['ready','failed'].includes(item.status):item.status===filter);
  return matchesStatus&&name.includes(normalizedQuery);
 }));
 async function upload(event:SubmitEvent){
  event.preventDefault();if(importDisabled)return;uploading=true;message='';dragging=false;dragDepth=0;
  const body=new FormData();body.set('title',title.trim());if(file)body.set('audio',file);
  const endpoint=source==='text'?'/api/recordings/text':source==='pdf'?'/api/recordings/pdf':source==='youtube'?'/api/recordings/youtube':'/api/recordings';
  const payload=source==='text'?{title:title.trim(),text:textContent,originalText:textOriginal,filename:textFilename,language:pdfLanguage,voices:{narrator:pdfVoices.narrator},speed:pdfSpeed,gap:pdfGap,skipSymbols}:source==='pdf'?{title:title.trim(),filename:pdfFilename,language:pdfLanguage,previewId:pdfPreviewId,thumbnail:pdfThumbnail,turns:pdfTurns,voices:pdfVoices,speed:pdfSpeed,gap:pdfGap}:{url:youtubeLink.trim(),title:title.trim()};
  try{const r=await fetch(endpoint,source==='mp3'?{method:'POST',body}:{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(payload)});if(!r.ok)throw new Error(await r.text());const data=await r.json();location.assign((source==='pdf'||source==='text')&&data.recordingIds?.length>1?'/library':`/recordings/${encodeURIComponent(data.recordingId)}`)}
  catch(e){message=e instanceof Error?e.message:'Không nhập được bài.';uploading=false}
 }
 onMount(()=>{
  const requested=new URLSearchParams(location.search).get('scope');if(requested&&['mine','shared','public','trash'].includes(requested))scope=requested;
  let disposed=false,unsubscribe:(()=>void)|undefined,accountKey:string|undefined;
  const loader=createLibraryLoader<{items:Item[];offline:boolean}>({
   fetch:async(requestedScope,signal)=>{const r=await fetch(`/api/sutras?scope=${requestedScope}`,{signal,cache:'no-store'});if(!r.ok)throw new Error();return {items:await r.json(),offline:r.headers.get('X-PQ-Dharma-Offline')==='1'}},
   data:data=>{items=data.items;listError='';savedCopy=data.offline},
   error:()=>{listError=navigator.onLine?'Không tải được thư viện. Hãy kiểm tra kết nối và thử lại.':'Thiết bị chưa lưu thư viện. Kết nối mạng và mở thư viện một lần để sử dụng ngoại tuyến.'},
   settled:()=>loading=false
  });
  // Resolve authentication once before requesting the account-specific library.
  void refreshAuth().then(()=>{
   if(disposed)return;
   unsubscribe=auth.subscribe(account=>{
    const key=account?.id??'';if(accountKey===key)return;accountKey=key;
    items=[];loading=true;listError='';savedCopy=false;
    void loader.reset(account?scope:'public');
   });
  });
  const refresh=()=>{if(!navigator.onLine&&items.length>0)return;void loader.refresh()};
  const timer=setInterval(refresh,5000);
  window.addEventListener('online',refresh);window.addEventListener('pq-dharma:offline-ready',refresh);
  return()=>{disposed=true;pdfSequence++;if(speechSample)URL.revokeObjectURL(speechSample);unsubscribe?.();loader.dispose();clearInterval(timer);window.removeEventListener('online',refresh);window.removeEventListener('pq-dharma:offline-ready',refresh)};
 });
</script>
<div class="eyebrow mt-6">MỘT CHÚT TĨNH LẶNG MỖI NGÀY</div>
<div class="library-heading"><div><h1>Thư viện kinh</h1><p>Chọn một bài để nghe và luyện từng lời.</p></div><button class="primary-btn" disabled={!$online||!$auth} onclick={openImport}>Nhập bài</button></div>
{#if savedCopy&&$online}<p class="saved-copy-note" role="status">Đang xem thư viện đã lưu. Trạng thái bài sẽ cập nhật khi kết nối lại.</p>{/if}
<section aria-label="Tìm và lọc bài kinh" class="library-tools">
 <div class="library-search-row">
  <label class="library-search-field" for="library-search"><span>Tìm bài kinh</span><input id="library-search" type="search" bind:value={query} placeholder="Tìm theo tên bài…"/></label>
  <label class="scope-filter" for="library-scope"><span>Phạm vi</span><Combobox id="library-scope" label="Phạm vi thư viện" value={$auth?scope:'public'} options={($auth?[{value:'mine',label:'Của tôi'},{value:'shared',label:'Được chia sẻ'},{value:'public',label:'Khám phá'},{value:'trash',label:'Đã xóa'}]:[{value:'public',label:'Khám phá'}])} onchange={value=>location.assign(`/library?scope=${value}`)}/></label>
 </div>
 <div class="library-filters" aria-label="Trạng thái bài">{#each filters as option}<button class="chip" class:chip-active={filter===option.value} aria-pressed={filter===option.value} onclick={()=>filter=option.value}>{option.label}</button>{/each}</div>
</section>
{#if listError}<p role="alert" class="panel text-red-800 mt-4">{listError}<button class="outline-btn mt-3" onclick={()=>location.reload()}>Thử lại</button></p>{/if}
{#if loading}<p class="panel mt-4" role="status">Đang tải thư viện…</p>
{:else if items.length===0&&!listError}<div class="library-empty"><Icon name="library" size={36}/><h2>Thư viện chưa có bài kinh</h2><p>Dán văn bản, tải TXT/PDF hoặc nhập YouTube, MP3 để bắt đầu.</p><button class="primary-btn" onclick={()=>importOpen=true}>Nhập bài đầu tiên</button></div>
{:else}
 <p class="library-count" aria-live="polite">{visible.length} bài kinh{query||filter!=='all'?` · trong ${items.length} bài`:''}</p>
 {#if shareMessage}<p role="status" class="saved-copy-note">{shareMessage}</p>{/if}
 <div class="library-grid">{#each visible as item (item.recordingId)}
  <article class="library-item">
  <a class="library-item-link" href={`/recordings/${encodeURIComponent(item.recordingId)}`}>
   <div class="recording-thumbnail">{#if item.thumbnailUrl}<img src={item.thumbnailUrl} alt="" width="480" height="270" loading="lazy" decoding="async" onerror={event=>{item.thumbnailUrl=undefined}}/>{:else}<Icon name="leaf" size={40}/>{/if}</div>
   <div class="recording-info"><h2>{item.title}</h2><p>{item.language==='en'?'Tiếng Anh':item.language}{#if item.durationMs&&item.durationMs>0} · <span aria-label={`Thời lượng ${formatDuration(item.durationMs)}`}>{formatDuration(item.durationMs)}</span>{/if} · {item.status==='ready'?'Nghe & luyện tụng':'Mở bài để xem tiến trình'}</p></div>
  </a>
  <div class="recording-card-actions">{#if scope==='shared'}<span class="share-role">{item.role==='editor'?'Người chỉnh sửa':'Người xem'}</span>{/if}<span class="recording-status" class:status-ready={item.status==='ready'} class:status-failed={item.status==='failed'}>{statusNames[item.status]||'Đang xử lý'}{#if !['ready','failed'].includes(item.status)} · {item.progress??0}%{/if}</span>{#if scope!=='trash'}<button type="button" class="card-share-btn" onclick={()=>shareItem(item)} aria-label={`Chia sẻ ${item.title}`}>Chia sẻ</button>{/if}</div>
  {#if item.owned&&scope==='trash'}<button class="card-share-btn" onclick={()=>void restoreItem(item)}>Khôi phục</button>{:else if item.canEdit}<button class="card-share-btn" onclick={()=>void manage(item)} aria-label={`Quản lý ${item.title}`}>⋯ Quản lý</button>{/if}
  </article>
 {/each}</div>
 {#if visible.length===0&&items.length>0}<div class="library-empty"><h2>Không tìm thấy bài phù hợp</h2><p>Thử tên khác hoặc đổi bộ lọc.</p><button class="outline-btn" onclick={()=>{query='';filter='all'}}>Xem tất cả</button></div>{/if}
{/if}
<Popup open={importOpen} title={regenerationTitle?'Tạo lại audio':'Nhập bài mới'} busy={uploading} onrequestclose={()=>importOpen=false} ondragover={dragOver} ondrop={dropFile} onclose={()=>{importOpen=false;dragging=false;dragDepth=0}}>
  <form id={importFormId} onsubmit={upload} class="upload-form">
   {#if regenerationTitle}<p class="text-sm">Tạo bản audio mới từ “{regenerationTitle}”. Kiểm tra nội dung, chọn giọng và nghe thử trước khi tạo. Bản hiện tại vẫn được giữ để so sánh.</p>{:else}
   <div class="library-filters" aria-label="Nguồn bài">{#each [{value:'youtube',label:'Link YouTube'},{value:'mp3',label:'File MP3'},{value:'pdf',label:'PDF → Audio'},{value:'text',label:'Văn bản'}] as option}<button type="button" class="chip" class:chip-active={source===option.value} aria-pressed={source===option.value} disabled={uploading||pdfLoading||speechTesting||textLoading||textChecking} onclick={()=>{clearSpeechSample();source=option.value as 'youtube'|'mp3'|'pdf'|'text';message='';dragging=false;dragDepth=0;if(title===autoTitle){title='';autoTitle=''}if(source==='mp3'&&file)selectFiles([file])}}>{option.label}</button>{/each}</div>{/if}
   {#if source==='youtube'}
    <label>Link YouTube<input type="url" bind:value={youtubeLink} required placeholder="https://www.youtube.com/watch?v=…" disabled={uploading}/></label>
    {#if previewLoading}<p role="status" class="text-xs text-stone-500">Đang lấy tên video…</p>{/if}
    {#if previewMessage}<p role="status" class="text-sm text-red-800">{previewMessage}</p>{/if}
   {/if}
   <label>Tên bài<input type="text" bind:value={title} maxlength={200} required placeholder="Tên bài kinh" disabled={uploading}/></label>
   {#if source==='mp3'}
   <input bind:this={fileInput} type="file" hidden accept=".mp3,audio/mpeg" disabled={uploading} aria-label="Chọn file MP3" onchange={e=>{const files=Array.from(e.currentTarget.files??[]);if(files.length)selectFiles(files)}}/>
   <button type="button" class="mp3-dropzone" class:dragging disabled={uploading} onclick={()=>fileInput?.click()} ondragenter={dragEnter} ondragleave={dragLeave} ondragover={dragOver}>
    <span class="mp3-file-mark" aria-hidden="true">MP3</span>
    <span class="dropzone-title">{dragging?'Thả file MP3 tại đây':file?'Kéo thả để đổi file MP3':'Kéo thả file MP3 vào đây'}</span>
    <span class="dropzone-hint">hoặc bấm để chọn file từ thiết bị</span>
   </button>
   {#if file}<div class="selected-mp3" aria-live="polite"><div><span class="selected-mp3-name">{file.name}</span><span class="selected-mp3-size">{(file.size/1_000_000).toLocaleString('vi-VN',{maximumFractionDigits:2})} MB</span></div><button type="button" class="icon-btn" disabled={uploading} onclick={clearFile} aria-label="Bỏ file MP3 đã chọn"><Icon name="x" size={18}/></button></div>{/if}
   {/if}
   {#if source==='text'}
    <label>Ngôn ngữ văn bản<Combobox label="Ngôn ngữ văn bản" bind:value={pdfLanguage} disabled={uploading||speechTesting} onchange={()=>{clearSpeechSample();pdfVoices=pdfLanguage==='vi'?{woman:'vi_ngoc_huyen',man:'vi_thien_tam_duc',narrator:'vi_thien_tam_duc'}:{woman:'bf_emma',man:'bm_george',narrator:'bf_emma'}}} options={[{value:'vi',label:'Tiếng Việt'},{value:'en',label:'Tiếng Anh'}]}/></label>
    <input bind:this={textInput} type="file" hidden accept=".txt,text/plain" aria-label="Chọn file TXT" disabled={uploading||textLoading||speechTesting} onchange={event=>{const selected=event.currentTarget.files?.[0];event.currentTarget.value='';void selectTextFile(selected)}}/>
    <button type="button" class="mp3-dropzone" class:dragging disabled={uploading||textLoading||speechTesting} onclick={()=>textInput?.click()} ondragenter={dragEnter} ondragleave={dragLeave} ondragover={dragOver}>
     <span class="mp3-file-mark" aria-hidden="true">TXT</span><span class="dropzone-title">{textLoading?'Đang đọc văn bản…':dragging?'Thả file TXT tại đây':'Chọn hoặc kéo thả file .txt'}</span><span class="dropzone-hint">UTF-8 · Tối đa 5 MB · Hoặc dán nội dung bên dưới</span>
    </button>
    {#if textFilename}<p class="text-xs text-stone-500">Đã đọc: {textFilename}</p>{/if}
    <label>Nội dung văn bản<textarea bind:value={textContent} rows={12} required disabled={uploading||textLoading||speechTesting} placeholder="Dán nội dung cần đọc tại đây…" onpaste={event=>{if(!textContent.trim())textOriginal=event.clipboardData?.getData('text/plain')??''}} oninput={clearSpeechSample}></textarea></label>
    <p class="text-xs text-stone-500">{textCount.toLocaleString('vi-VN')} / 1.200.000 ký tự · Mỗi đoạn xuống dòng được giữ trọn; đoạn dài chỉ tách ở dấu kết câu (. … ? !). Bạn có thể sửa nội dung trước khi tạo audio. Bài dài tự chia thành nhiều phần.</p>
    <label><input type="checkbox" bind:checked={skipSymbols} disabled={uploading||speechTesting} onchange={clearSpeechSample}/> Bỏ qua dòng chỉ có ký hiệu</label>
    <button type="button" class="outline-btn" disabled={uploading||textChecking||textLoading||!textContent.trim()||textCount>1200000||!$online} onclick={checkText}>{textChecking?'Đang kiểm tra…':'Kiểm tra văn bản'}</button>
    {#if textReady}<p role="status">Đã kiểm tra: {textTurns.length} đoạn đọc · {textParts} phần audio{#if textSkipped>0} · Bỏ qua {textSkipped} dòng chỉ có ký hiệu{/if}.</p>
    {:else if textContent.trim()}<p role="status" class="text-xs text-stone-500">Kiểm tra văn bản sau khi sửa để tiếp tục tạo audio.</p>{/if}
    <p class="text-xs text-stone-500">Gợi ý đọc bài dài: Thiền Tâm Đức, Ngọc Huyền hoặc Mỹ Duyên. Nghe thử cùng một đoạn để chọn giọng phù hợp.</p>
    <div class="pdf-voice-settings">
     <label>Giọng đọc<Combobox label="Giọng đọc văn bản" bind:value={pdfVoices.narrator} disabled={uploading||speechTesting} options={voiceOptions} onchange={clearSpeechSample}/></label>
     <label>Tốc độ đọc<Combobox label="Tốc độ đọc văn bản" bind:value={pdfSpeed} disabled={uploading||speechTesting} options={[{value:.85,label:'Chậm · 0.85×'},{value:1,label:'Bình thường · 1×'},{value:1.15,label:'Nhanh · 1.15×'}]} onchange={clearSpeechSample}/></label>
     <label>Nghỉ thêm giữa đoạn<Combobox label="Nghỉ thêm giữa đoạn văn bản" bind:value={pdfGap} disabled={uploading||speechTesting} options={[{value:0,label:'Không nghỉ thêm'},{value:.15,label:'Nhẹ · 0.15 giây'},{value:.3,label:'0.3 giây'},{value:.5,label:'0.5 giây'},{value:1,label:'1 giây'},{value:2,label:'2 giây'}]}/></label>
    </div>
    <button type="button" class="outline-btn" disabled={!textReady||speechTesting||uploading||!$online} onclick={testSpeech}>{speechTesting?'Đang tạo giọng thử…':'Nghe thử đoạn đầu'}</button>
    {#if speechSample}<audio controls src={speechSample}>Giọng đọc thử</audio>{/if}
   {/if}
   {#if source==='pdf'}
    <label>Ngôn ngữ tài liệu<Combobox label="Ngôn ngữ tài liệu" bind:value={pdfLanguage} onchange={changePDFLanguage} disabled={uploading||pdfLoading||speechTesting||!!regenerationTitle} options={[{value:'vi',label:'Tiếng Việt'},{value:'en',label:'Tiếng Anh'}]}/></label>
    {#if !regenerationTitle}
    <input bind:this={pdfInput} type="file" hidden accept=".pdf,application/pdf" disabled={uploading||pdfLoading||speechTesting} aria-label="Chọn file PDF" onchange={event=>{const files=Array.from(event.currentTarget.files??[]);event.currentTarget.value='';if(files.length)selectPDFs(files)}}/>
    <button type="button" class="mp3-dropzone" class:dragging disabled={uploading||pdfLoading||speechTesting} aria-busy={pdfLoading} onclick={()=>pdfInput?.click()} ondragenter={dragEnter} ondragleave={dragLeave} ondragover={dragOver}>
     <span class="mp3-file-mark" aria-hidden="true">PDF</span>
     <span class="dropzone-title">{pdfLoading?'Đang đọc nội dung PDF…':dragging?'Thả file PDF tại đây':pdfFilename?'Kéo thả để đổi file PDF':'Kéo thả file PDF vào đây'}</span>
     <span class="dropzone-hint">hoặc bấm để chọn file từ thiết bị · Tối đa 200 MB</span>
    </button>
    {#if pdfFilename}<p class="selected-mp3" aria-live="polite"><span class="selected-mp3-name">{pdfFilename}</span> <a href={`/api/pdf/previews/${pdfPreviewId}/source`} target="_blank" rel="noreferrer" class="underline">Xem PDF gốc</a></p>{/if}
    <p class="text-xs text-stone-500">PDF có văn bản hoặc bản scan · Tối đa 200 MB, 300 trang, 1.200.000 ký tự. Trang scan được nhận dạng tự động; hãy kiểm tra lại dấu và thứ tự nội dung. Nội dung dài tự chia thành nhiều phần audio. Nội dung được đọc bằng giọng AI trên server.</p>
    {#if pdfFailed&&!pdfLoading}<button type="button" class="outline-btn" onclick={()=>void retryPDF()}>Thử lại các trang chưa hoàn tất</button>{/if}
    {#if pdfLoading}<progress max="100" value={pdfProgress} aria-label="Tiến độ đọc PDF"></progress><p role="status">{pdfStatus} · {pdfProgress}%</p>{/if}
    {/if}
    {#if pdfTurns.length}
     <p class="text-xs text-stone-500">Gợi ý đọc bài dài: Thiền Tâm Đức, Ngọc Huyền hoặc Mỹ Duyên. Nghe thử cùng một đoạn để chọn giọng phù hợp.</p>
    <div class="pdf-voice-settings">
      {#each pdfSpeakers as speaker}<label>Giọng {speaker==='woman'?'Woman':speaker==='man'?'Man':'người dẫn chuyện'}<Combobox label={`Giọng ${speaker==='woman'?'Woman':speaker==='man'?'Man':'người dẫn chuyện'}`} bind:value={pdfVoices[speaker]} disabled={uploading} options={voiceOptions}/></label>{/each}
      <label>Tốc độ đọc<Combobox label="Tốc độ đọc" bind:value={pdfSpeed} disabled={uploading} options={[{value:.85,label:"Chậm · 0.85×"},{value:1,label:"Bình thường · 1×"},{value:1.15,label:"Nhanh · 1.15×"}]}/></label>
      <label>Nghỉ thêm giữa lượt<Combobox label="Nghỉ thêm giữa lượt" bind:value={pdfGap} disabled={uploading} options={[{value:0,label:"Không nghỉ thêm"},{value:.15,label:"Nhẹ · 0.15 giây"},{value:.3,label:"0.3 giây"},{value:.5,label:"0.5 giây"},{value:1,label:"1 giây"},{value:2,label:"2 giây"}]}/></label>
     </div>
     <button type="button" class="outline-btn" disabled={speechTesting||uploading||!pdfValid} onclick={testSpeech}>{speechTesting?'Đang tạo giọng thử…':'Nghe thử đoạn đầu'}</button>
     {#if speechSample}<audio controls src={speechSample}>Giọng đọc thử</audio>{/if}
     <div class="pdf-review-heading"><h3>Xem và sửa lời · {pdfTurns.length} lượt</h3><p>Nhãn người nói chỉ dùng để chọn giọng, không được đọc thành tiếng. Kiểm tra tiêu đề, số trang và nội dung trước khi tạo audio.</p></div>
     <div class="pdf-turns">{#each pdfTurns.slice(pdfReviewPage*20,(pdfReviewPage+1)*20) as turn,localIndex}{@const index=pdfReviewPage*20+localIndex}
      <fieldset class="pdf-turn" disabled={uploading}><legend>Lượt {index+1}</legend>
       <div class="pdf-turn-actions"><label>Người nói<Combobox label="Người nói" bind:value={turn.speaker} options={[{value:"woman",label:"Woman"},{value:"man",label:"Man"},{value:"narrator",label:"Người dẫn chuyện"}]}/></label><button type="button" class="outline-btn" onclick={()=>{pdfTurns=pdfTurns.filter((_,i)=>i!==index)}} aria-label={`Xóa lượt ${index+1}`}>Xóa</button></div>
       <label>Lời đọc<textarea bind:value={turn.text} rows={3} maxlength={4000} required></textarea></label>
      </fieldset>
     {/each}</div>
     <div class="pdf-turn-actions"><button type="button" class="outline-btn" disabled={pdfReviewPage===0} onclick={()=>pdfReviewPage--}>Trước</button><span>Trang sửa lời {pdfReviewPage+1}/{Math.max(1,Math.ceil(pdfTurns.length/20))}</span><button type="button" class="outline-btn" disabled={(pdfReviewPage+1)*20>=pdfTurns.length} onclick={()=>pdfReviewPage++}>Tiếp</button></div>
     <button type="button" class="outline-btn" disabled={uploading||pdfTurns.length>=20000} onclick={()=>{pdfTurns=[...pdfTurns,{speaker:'narrator',text:''}]}}>Thêm lượt đọc</button>
     {#if !pdfValid}<p role="status" class="text-sm text-red-800">Mỗi lượt cần 1–4.000 ký tự, tổng tối đa 1.200.000 ký tự.</p>{/if}
    {/if}
   {:else if source!=='text'}
   <p class="text-xs text-stone-500">Tiếng Anh · Tối đa 200 MB, 4 giờ. Lời và IPA được tạo tự động; bạn có thể nghe và sửa sau khi xử lý.</p>
   {/if}
   {#if message}<p role="alert" class="text-sm text-red-800">{message}</p>{/if}
  </form>
 {#snippet footer()}<div class="user-dialog-actions"><button type="button" class="outline-btn" disabled={uploading} onclick={()=>importOpen=false}>Đóng</button>   <button class="primary-btn" type="submit" form={importFormId} disabled={importDisabled}>{uploading?'Đang nhập bài…':regenerationTitle?'Tạo bản audio mới':source==='text'?'Tạo audio từ văn bản':source==='pdf'?'Tạo audio từ PDF':'Import & tạo lời'}</button></div>{/snippet}
</Popup>

{#if managing}<Popup open title="Quản lý bài nghe" busy={saving} class="user-dialog" onrequestclose={()=>managing=null} onclose={()=>managing=null}>
 <form id={manageFormId} class="upload-form" onsubmit={e=>{e.preventDefault();void saveItem()}}><label>Tên bài<input bind:value={manageTitle} maxlength={200} required disabled={saving}/></label>
 <div class="panel mt-4"><h3>Tạo lại audio</h3><p class="text-sm">Dùng nội dung đã lưu, chỉnh sửa và chọn giọng để tạo bản mới.</p><button type="button" class="outline-btn mt-3" disabled={saving||regenerationLoading||!regenerationDraft||!$online} onclick={regenerateAudio}>{regenerationLoading?'Đang tải nội dung…':'Tạo lại audio'}</button>{#if regenerationMessage}<p role="status" class="text-xs mt-2">{regenerationMessage}</p>{/if}</div>
 {#if manageError}<p role="alert">{manageError}</p>{/if}</form>
 {#snippet footer()}<div class="popup-manage-actions">{#if managing?.owned}<button type="button" class="outline-btn danger-text" disabled={saving} onclick={()=>void deleteItem()}>Xóa bài</button>{/if}<div class="user-dialog-actions"><button type="button" class="outline-btn" disabled={saving} onclick={()=>managing=null}>Đóng</button><button type="submit" form={manageFormId} class="primary-btn" disabled={saving}>{saving?'Đang lưu…':'Lưu'}</button></div></div>{/snippet}
</Popup>{/if}

{#if sharing}{#key sharing.recordingId}<ShareDialog recordingId={sharing.recordingId} title={sharing.title} onclose={()=>sharing=null} onsaved={visibility=>{if(sharing)sharing.visibility=visibility}}/>{/key}{/if}
