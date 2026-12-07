import { useCallback, useEffect, useRef, useState, type FormEvent, type SyntheticEvent } from 'react';
import { Button } from '../ui';
import { VideoCourses } from './VideoCourses';
import { EbookLibrary } from './EbookLibrary';
import { AudioMiniPlayer, MusicLibrary } from './MusicLibrary';
import { LibraryOrganization } from './LibraryOrganization';
import { DismissibleError } from './DismissibleError';
import './navigation.css';
import type { PDFDocumentProxy } from 'pdfjs-dist';

type Item = { id: number; path: string; name: string; extension: string; type: string; size: number; modifiedAt: string; partialHash: string; removed: boolean; width?: number; height?: number; takenAt?: string; exif?: string; pages?: number };
type ScanProgress = { visited: number; indexed: number; errors: number; done: boolean; message?: string };
type Annotation = { id:number; page:number; kind:string; text:string; color:string; createdAt:string };
type PDFTextGlyph = {str:string;transform:number[];width:number};
const sizeLabel = (size: number) => size < 1024 ? `${size} B` : size < 1024 ** 2 ? `${(size / 1024).toFixed(1)} KB` : `${(size / 1024 ** 2).toFixed(1)} MB`;

type Section = 'home' | 'photos' | 'videos' | 'audio' | 'pdf' | 'ebook' | 'other' | 'organization';
const navigation: {id:Section;label:string;href:string}[] = [
  {id:'home',label:'Início',href:'/'},{id:'photos',label:'Fotos',href:'/fotos'},
  {id:'videos',label:'Vídeos',href:'/videos'},{id:'audio',label:'Músicas',href:'/musicas'},
  {id:'pdf',label:'PDFs',href:'/pdfs'},{id:'ebook',label:'E-books',href:'/ebooks'},
  {id:'other',label:'Outros',href:'/outros'},{id:'organization',label:'Busca e organização',href:'/organizacao'},
];
const catalogTypes: Partial<Record<Section,string>> = {photos:'photo',videos:'video',pdf:'pdf',other:'other'};
const catalogEntries:{id:Section;label:string;description:string;icon:string;tone:string}[] = [
  {id:'photos',label:'Fotos',description:'Imagens e fotografias',icon:'▧',tone:'sage'},
  {id:'videos',label:'Vídeos',description:'Aulas e outros vídeos',icon:'▷',tone:'blue'},
  {id:'audio',label:'Músicas',description:'Faixas, álbuns e playlists',icon:'♫',tone:'clay'},
  {id:'pdf',label:'PDFs',description:'Documentos com leitura salva',icon:'▤',tone:'sand'},
  {id:'ebook',label:'E-books',description:'Livros e progresso de leitura',icon:'▣',tone:'sage'},
  {id:'other',label:'Outros arquivos',description:'Demais arquivos catalogados',icon:'•',tone:'clay'},
];
const sectionFromPath = (pathname:string):Section => navigation.find((entry)=>entry.href!=='/'&&entry.href===pathname.replace(/\/+$/,''))?.id||'home';

export function App(){
  const [section,setSection]=useState<Section>(()=>sectionFromPath(window.location.pathname));
  const [items,setItems]=useState<Item[]>([]); const [folders,setFolders]=useState<string[]>([]); const [folder,setFolder]=useState('');
  const [page,setPage]=useState(1); const [total,setTotal]=useState(0); const [progress,setProgress]=useState<ScanProgress|null>(null);
  const [scanning,setScanning]=useState(false); const [selected,setSelected]=useState<Item|null>(null); const [error,setError]=useState('');
  const [homeSearch,setHomeSearch]=useState('');
  const navigate=useCallback((destination:Section,query='')=>{
    const entry=navigation.find((item)=>item.id===destination)!;
    const suffix=destination==='organization'&&query.trim()?'?q='+encodeURIComponent(query.trim()):'';
    window.history.pushState({},'',entry.href+suffix); setSection(destination); setFolder(''); setPage(1); setError('');
    window.scrollTo({top:0,behavior:'smooth'});
  },[]);
  useEffect(()=>{const onPopState=()=>{setSection(sectionFromPath(window.location.pathname));setFolder('');setPage(1);setError('')};window.addEventListener('popstate',onPopState);return()=>window.removeEventListener('popstate',onPopState)},[]);
  const refresh=useCallback(async()=>{
    if(!catalogTypes[section]){setItems([]);setTotal(0);setFolders([]);return}
    try{const params=new URLSearchParams({page:String(page),pageSize:'50',type:catalogTypes[section]!});if(folder)params.set('folder',folder);
      const [listing,tree]=await Promise.all([fetch('/api/items?'+params),fetch('/api/folders')]);if(!listing.ok||!tree.ok)throw new Error('Não foi possível carregar o catálogo.');
      const data=await listing.json();const folderData=await tree.json();setItems(data.items||[]);setTotal(data.total||0);setFolders(folderData.folders||[]);setError('')
    }catch(e){setError(e instanceof Error?e.message:'Falha ao carregar o catálogo.')}
  },[folder,page,section]);
  useEffect(()=>{void refresh()},[refresh]);
  const startScan=async()=>{
    setError('');setProgress({visited:0,indexed:0,errors:0,done:false});
    try{const response=await fetch('/api/scan',{method:'POST'});if(!response.ok)throw new Error(response.status===409?'Uma varredura já está em andamento.':'Não foi possível iniciar a varredura.');
      setScanning(true);const events=new EventSource('/api/scan/events');
      events.addEventListener('progress',(event)=>{const next=JSON.parse((event as MessageEvent).data) as ScanProgress;setProgress(next);setScanning(!next.done);if(next.done){events.close();void refresh();window.dispatchEvent(new Event('catalog-updated'))}});
      events.onerror=()=>{events.close();setScanning(false)}
    }catch(e){setError(e instanceof Error?e.message:'Falha ao iniciar a varredura.')}
  };
  const openItem=async(item:Item)=>{
    try{const response=await fetch('/api/items/'+item.id);if(!response.ok)return;const detail=await response.json() as Item;
      if(detail.type==='video'){window.dispatchEvent(new CustomEvent('play-video',{detail}));return}
      if(detail.type==='ebook'){window.dispatchEvent(new CustomEvent('open-ebook',{detail}));return}
      if(detail.type==='audio'){const trackResponse=await fetch('/api/music/'+detail.id);if(trackResponse.ok){const track=await trackResponse.json();window.dispatchEvent(new CustomEvent('play-audio',{detail:{tracks:[track],startIndex:0}}));return}}
      setSelected(detail)
    }catch{setError('Não foi possível abrir o arquivo.')}
  };
  const close=()=>setSelected(null); const photos=items.filter((item)=>item.type==='photo');
  const pageTitles:Partial<Record<Section,{eyebrow:string;title:string;description:string}>>={
    photos:{eyebrow:'CATÁLOGO LOCAL',title:'Fotos',description:'Suas imagens e fotografias, organizadas em uma página própria.'},
    videos:{eyebrow:'CATÁLOGO LOCAL',title:'Vídeos',description:'Continue suas aulas e explore os vídeos da biblioteca.'},
    pdf:{eyebrow:'CATÁLOGO LOCAL',title:'PDFs',description:'Encontre documentos e retome sua leitura.'},
    other:{eyebrow:'CATÁLOGO LOCAL',title:'Outros arquivos',description:'Arquivos que não pertencem às outras categorias.'},
  };
  return <main className="app-shell">
    <header className="topbar">
      <a className="brand" href="/" aria-label="Biblioteca do SSD, início" onClick={(event)=>{event.preventDefault();navigate('home')}}><span className="brand-mark" aria-hidden="true">b.</span><span>Biblioteca<span className="brand-muted"> do SSD</span></span></a>
      <nav className="main-nav" aria-label="Navegação principal">{navigation.map((entry)=><a key={entry.id} href={entry.href} aria-current={section===entry.id?'page':undefined} onClick={(event)=>{event.preventDefault();navigate(entry.id)}}>{entry.label}</a>)}</nav>
      <div className="local-badge"><span/> Neste dispositivo</div>
    </header>

    {section==='home'&&<>
      <section className="welcome" aria-labelledby="welcome-title"><div className="welcome-copy"><p className="eyebrow">SEU ESPAÇO DE ESTUDO</p><h1 id="welcome-title">Tudo o que você<br/><span>quer aprender.</span></h1><p className="welcome-description">Explore os arquivos da sua biblioteca local. Seus materiais ficam sempre com você.</p><Button onClick={()=>document.getElementById('catalogo-local')?.scrollIntoView({behavior:'smooth'})}>Explorar catálogo <span aria-hidden="true">↓</span></Button></div><div className="welcome-art" aria-hidden="true"><div className="orbit orbit-one"/><div className="orbit orbit-two"/><div className="book-stack"><div className="book book-back"/><div className="book book-mid"/><div className="book book-front"><span>APRENDER<br/>COM CALMA</span></div></div><span className="sparkle sparkle-one">✳</span><span className="sparkle sparkle-two">✦</span></div></section>
      <section className="home-resume home-section" aria-label="Retome de onde parou"><VideoCourses mode="resume"/></section>
      <section className="home-organization home-section" aria-labelledby="home-organization-title"><div className="home-section-heading"><div><p className="eyebrow">BUSCA E ORGANIZAÇÃO</p><h2 id="home-organization-title">Encontre e organize seus materiais</h2></div><button className="text-action" onClick={()=>navigate('organization')}>Abrir ferramentas <span aria-hidden="true">→</span></button></div><form className="home-search" onSubmit={(event)=>{event.preventDefault();navigate('organization',homeSearch)}}><label htmlFor="home-search-input">Buscar em toda a biblioteca</label><div><input id="home-search-input" value={homeSearch} onChange={(event)=>setHomeSearch(event.target.value)} placeholder="Ex.: fotossíntese, álgebra ou um autor"/><button className="phase-five-primary" type="submit">⌕ Buscar</button></div><p>Pesquise por nome, metadados e texto de PDFs e EPUBs. Gerencie também favoritos, tags e coleções.</p></form></section>
      <section id="catalogo-local" className="home-catalog home-section" aria-labelledby="home-catalog-title"><div className="home-section-heading"><div><p className="eyebrow">CATÁLOGO LOCAL</p><h2 id="home-catalog-title">Explore por tipo de arquivo</h2></div><Button onClick={startScan}>{scanning?'Varredura em andamento…':'↻  Varrer biblioteca'}</Button></div>{progress&&<div className="scan-status" role="status"><span>{progress.done?progress.message:'Lendo arquivos… '+progress.visited+' visitados'}</span><span>{progress.indexed} indexados{progress.errors?' · '+progress.errors+' erros':''}</span></div>}<DismissibleError message={error} onDismiss={()=>setError('')} className="inline-error"/><div className="catalog-home-grid">{catalogEntries.map((entry)=><button key={entry.id} className="catalog-home-card" onClick={()=>navigate(entry.id)}><span className={'card-icon '+entry.tone} aria-hidden="true">{entry.icon}</span><span className="card-copy"><strong>{entry.label}</strong><small>{entry.description}</small></span><span className="card-arrow" aria-hidden="true">→</span></button>)}</div></section>
    </>}

    {section==='organization'&&<LibraryOrganization onOpen={(id)=>{void openItem({id} as Item)}}/>}
    {section==='audio'&&<MusicLibrary/>}
    {section==='ebook'&&<PageHeading eyebrow="CATÁLOGO LOCAL" title="E-books" description="Sua estante de livros digitais e o progresso de leitura."/>}
    {pageTitles[section]&&<PageHeading {...pageTitles[section]!}/>}
    {section==='videos'&&<CatalogPage items={items} folders={folders} folder={folder} page={page} total={total} scanning={scanning} progress={progress} error={error} setFolder={(value)=>{setFolder(value);setPage(1)}} setPage={setPage} onOpen={(item)=>void openItem(item)} onScan={startScan} onDismissError={()=>setError('')} title="Todos os vídeos"/>}
    {section==='photos'&&<CatalogPage items={items} folders={folders} folder={folder} page={page} total={total} scanning={scanning} progress={progress} error={error} setFolder={(value)=>{setFolder(value);setPage(1)}} setPage={setPage} onOpen={(item)=>void openItem(item)} onScan={startScan} onDismissError={()=>setError('')} title="Todas as fotos"/>}
    {section==='pdf'&&<CatalogPage items={items} folders={folders} folder={folder} page={page} total={total} scanning={scanning} progress={progress} error={error} setFolder={(value)=>{setFolder(value);setPage(1)}} setPage={setPage} onOpen={(item)=>void openItem(item)} onScan={startScan} onDismissError={()=>setError('')} title="Todos os PDFs"/>}
    {section==='other'&&<CatalogPage items={items} folders={folders} folder={folder} page={page} total={total} scanning={scanning} progress={progress} error={error} setFolder={(value)=>{setFolder(value);setPage(1)}} setPage={setPage} onOpen={(item)=>void openItem(item)} onScan={startScan} onDismissError={()=>setError('')} title="Todos os outros arquivos"/>}
    {section==='videos'&&<VideoCourses mode="library"/>}
    {section!=='home'&&section!=='videos'&&<VideoCourses mode="player-only"/>}
    <AudioMiniPlayer/>
    <EbookLibrary mode={section==='ebook'?'library':'reader-only'}/>
    <footer><span>Feito para aprender no seu tempo.</span><span>Seus dados ficam no seu SSD <span className="lock">▣</span></span></footer>
    {selected?.type==='photo'&&<PhotoViewer item={selected} onClose={close} onNext={(direction)=>{const at=photos.findIndex((item)=>item.id===selected.id);const next=photos[at+direction];if(next)setSelected(next)}}/>}
    {selected?.type==='pdf'&&<PDFReader item={selected} onClose={close}/>}
    {selected&&selected.type!=='photo'&&selected.type!=='pdf'&&<div className="modal-backdrop" onMouseDown={(event)=>{if(event.target===event.currentTarget)close()}}><section className="modal" role="dialog" aria-modal="true" aria-labelledby="detail-title"><button className="modal-close" onClick={close} aria-label="Fechar">×</button><p className="eyebrow">DETALHE DO ARQUIVO</p><h2 id="detail-title">{selected.name}</h2><p>{selected.path}</p><p>{sizeLabel(selected.size)} · {selected.type}</p></section></div>}
  </main>;
}

function PageHeading({eyebrow,title,description}:{eyebrow:string;title:string;description:string}) {
  return <section className="page-heading"><p className="eyebrow">{eyebrow}</p><h1>{title}</h1><p>{description}</p></section>;
}

function CatalogPage({items,folders,folder,page,total,scanning,progress,error,setFolder,setPage,onOpen,onScan,onDismissError,title}:{
  items:Item[];folders:string[];folder:string;page:number;total:number;scanning:boolean;progress:ScanProgress|null;error:string;
  setFolder:(value:string)=>void;setPage:(value:number)=>void;onOpen:(item:Item)=>void;onScan:()=>void;onDismissError:()=>void;title:string;
}) {
  return <section className="explorer" aria-labelledby="explorer-title"><div className="explorer-heading"><div><p className="eyebrow">CATÁLOGO LOCAL</p><h2 id="explorer-title">{title}</h2><p>Arquivos e pastas indexados no SSD</p></div><Button onClick={onScan}>{scanning?'Varredura em andamento…':'↻  Varrer biblioteca'}</Button></div>
    {progress&&<div className="scan-status" role="status"><span>{progress.done?progress.message:'Lendo arquivos… '+progress.visited+' visitados'}</span><span>{progress.indexed} indexados{progress.errors?' · '+progress.errors+' erros':''}</span></div>}<DismissibleError message={error} onDismiss={onDismissError} className="inline-error"/>
    <div className="browse-controls"><label htmlFor="folder-filter">Pasta</label><select id="folder-filter" value={folder} onChange={(event)=>setFolder(event.target.value)}><option value="">Todas as pastas</option>{folders.filter(Boolean).map((name)=><option key={name} value={name}>{name}</option>)}</select></div>
    {items.length?<div className={items[0]?.type==='photo'?'photo-grid':'item-list'}>{items.map((item)=><button className={item.type==='photo'?'photo-card item-row':'item-row'} key={item.id} onClick={()=>onOpen(item)}>{(item.type==='photo'||item.type==='pdf'||item.type==='video'||item.type==='ebook')&&<MediaThumbnail item={item}/>}<span className={'item-type '+item.type}>{item.type==='photo'?'▧':item.type==='video'?'▷':item.type==='audio'?'♫':item.type==='pdf'?'▤':item.type==='ebook'?'▧':'•'}</span><span className="item-main"><strong>{item.name}</strong><small>{item.type==='photo'?new Date(item.takenAt||item.modifiedAt).toLocaleDateString():item.path}</small></span><span className="item-meta">{item.type==='pdf'&&item.pages?item.pages+' páginas':sizeLabel(item.size)}</span><span className="item-open" aria-hidden="true">›</span></button>)}</div>:<div className="empty-catalog"><span aria-hidden="true">⌕</span><strong>Nenhum arquivo nesta seleção</strong><p>Inicie uma varredura para catalogar os arquivos da pasta configurada.</p></div>}
    <div className="pagination"><span>{total} arquivo{total===1?'':'s'}</span><div><button disabled={page<=1} onClick={()=>setPage(page-1)}>← Anterior</button><span>Página {page} de {Math.max(1,Math.ceil(total/50))}</span><button disabled={page*50>=total} onClick={()=>setPage(page+1)}>Próxima →</button></div></div>
  </section>;
}

function MediaThumbnail({item}:{item:Item}){
  const [retried,setRetried]=useState(false);
  const onError=async(event:SyntheticEvent<HTMLImageElement>)=>{const image=event.currentTarget;if(item.type!=='pdf'||retried){image.style.display='none';return}setRetried(true);try{const library=await import('pdfjs-dist');const worker=await import('pdfjs-dist/build/pdf.worker.min.mjs?url');library.GlobalWorkerOptions.workerSrc=worker.default;const doc=await library.getDocument(`/media/${item.id}`).promise;const page=await doc.getPage(1);const original=page.getViewport({scale:1});const viewport=page.getViewport({scale:320/Math.max(original.width,original.height)});const canvas=window.document.createElement('canvas');canvas.width=viewport.width;canvas.height=viewport.height;const context=canvas.getContext('2d');if(!context)throw new Error('canvas indisponível');context.fillStyle='#fff';context.fillRect(0,0,canvas.width,canvas.height);await page.render({canvasContext:context,viewport}).promise;const blob=await new Promise<Blob>((resolve,reject)=>canvas.toBlob(value=>value?resolve(value):reject(new Error('não foi possível gerar a capa')),'image/jpeg',.86));const saved=await fetch(`/thumb/${item.id}?size=320`,{method:'POST',headers:{'Content-Type':'image/jpeg'},body:blob});if(!saved.ok)throw new Error('não foi possível armazenar a capa');image.src=`/thumb/${item.id}?size=320`}catch{image.style.display='none'}};
  return <img className="item-thumb" src={item.type==='ebook'?`/api/ebooks/${item.id}/cover`:`/thumb/${item.id}?size=320`} loading="lazy" alt={item.type==='pdf'||item.type==='ebook'?`Capa de ${item.name}`:''} onError={event=>void onError(event)}/>;
}

function PhotoViewer({item,onClose,onNext}:{item:Item;onClose:()=>void;onNext:(direction:number)=>void}){
  const [zoom,setZoom]=useState(1);const [full,setFull]=useState(false);const viewerRef=useRef<HTMLDivElement>(null);let exif:Record<string,string|number>={};try{exif=item.exif?JSON.parse(item.exif):{}}catch{}
  const toggleFullscreen=async()=>{try{if(document.fullscreenElement){await document.exitFullscreen()}else{await viewerRef.current?.requestFullscreen()}}catch{setFull(value=>!value)}};
  useEffect(()=>{const onKey=(event:KeyboardEvent)=>{if(event.key==='Escape')onClose();if(event.key==='ArrowRight')onNext(1);if(event.key==='ArrowLeft')onNext(-1);if(event.key==='+'||event.key==='=')setZoom(value=>Math.min(4,value+.25));if(event.key==='-')setZoom(value=>Math.max(.5,value-.25));if(event.key==='f')void toggleFullscreen()};const onFullscreen=()=>setFull(Boolean(document.fullscreenElement));window.addEventListener('keydown',onKey);document.addEventListener('fullscreenchange',onFullscreen);return()=>{window.removeEventListener('keydown',onKey);document.removeEventListener('fullscreenchange',onFullscreen)}},[item.id,onClose,onNext]);
  return <div ref={viewerRef} className={`viewer-backdrop ${full?'viewer-full':''}`} role="dialog" aria-modal="true" aria-label={`Foto ${item.name}`}><header className="viewer-toolbar"><div><strong>{item.name}</strong><small>{item.takenAt?new Date(item.takenAt).toLocaleString():'Data não disponível'}</small></div><div className="viewer-actions"><button onClick={()=>setZoom(value=>Math.max(.5,value-.25))} aria-label="Diminuir zoom">−</button><span>{Math.round(zoom*100)}%</span><button onClick={()=>setZoom(value=>Math.min(4,value+.25))} aria-label="Aumentar zoom">+</button><button onClick={()=>void toggleFullscreen()} aria-label="Tela cheia">⛶</button><button onClick={onClose} aria-label="Fechar">×</button></div></header><button className="viewer-arrow previous" onClick={()=>onNext(-1)} aria-label="Foto anterior">‹</button><div className="viewer-image-wrap"><img src={`/media/${item.id}`} alt={item.name} style={{transform:`scale(${zoom})`}}/></div><button className="viewer-arrow next" onClick={()=>onNext(1)} aria-label="Próxima foto">›</button><aside className="exif-panel"><span>{item.width&&item.height?`${item.width} × ${item.height}`:'Dimensões indisponíveis'}</span><span>{exif.make} {exif.model}</span><span>{exif.takenAt?new Date(String(exif.takenAt)).toLocaleString():''}</span></aside></div>
}

function PDFReader({item,onClose}:{item:Item;onClose:()=>void}){
  const [pdfjs,setPdfjs]=useState<typeof import('pdfjs-dist')|null>(null);const [document,setDocument]=useState<PDFDocumentProxy|null>(null);const [page,setPage]=useState(1);const [annotations,setAnnotations]=useState<Annotation[]>([]);const [text,setText]=useState('');const [kind,setKind]=useState('bookmark');const [outline,setOutline]=useState<{title:string;page:number;depth:number}[]>([]);const [query,setQuery]=useState('');const [results,setResults]=useState<{page:number;snippet:string}[]>([]);const [searching,setSearching]=useState(false);const [pageText,setPageText]=useState<{text:string;left:number;top:number;width:number;height:number}[]>([]);const [error,setError]=useState('');const canvasRef=useRef<HTMLCanvasElement>(null);
  const max=document?.numPages||item.pages||1;
  useEffect(()=>{const canvas=canvasRef.current;if(!canvas||!document||!pdfjs)return;let cancelled=false;void (async()=>{try{const pdfPage=await document.getPage(page);const viewport=pdfPage.getViewport({scale:1.35});const context=canvas.getContext('2d');if(!context)return;canvas.width=viewport.width*window.devicePixelRatio;canvas.height=viewport.height*window.devicePixelRatio;canvas.style.width=`${viewport.width}px`;canvas.style.height=`${viewport.height}px`;context.setTransform(window.devicePixelRatio,0,0,window.devicePixelRatio,0,0);await pdfPage.render({canvasContext:context,viewport}).promise;if(cancelled)return;const content=await pdfPage.getTextContent();const glyphs=content.items as unknown as PDFTextGlyph[];const boxes=glyphs.filter(entry=>typeof entry.str==='string'&&Array.isArray(entry.transform)).map(entry=>{const transform=pdfjs.Util.transform(viewport.transform,entry.transform);const height=Math.hypot(transform[2],transform[3]);return{text:entry.str,left:transform[4],top:transform[5]-height,width:entry.width*viewport.scale,height}});setPageText(boxes)}catch{if(!cancelled)setError('Não foi possível renderizar esta página.')}})();return()=>{cancelled=true}},[document,page,pdfjs]);
  const reloadNotes=useCallback(async()=>{const response=await fetch(`/api/pdf/${item.id}/annotations`);if(response.ok){const data=await response.json();setAnnotations(data.annotations)}},[item.id]);
  useEffect(()=>{let cancelled=false;let loadingTask:{destroy:()=>Promise<void>}|undefined;void (async()=>{try{const library=await import('pdfjs-dist');const worker=await import('pdfjs-dist/build/pdf.worker.min.mjs?url');library.GlobalWorkerOptions.workerSrc=worker.default;const task=library.getDocument(`/media/${item.id}`);loadingTask=task;const [doc,position]=await Promise.all([task.promise,fetch(`/api/pdf/${item.id}/progress`).then(r=>r.json()).catch(()=>({page:1}))]);await reloadNotes();if(cancelled){await task.destroy();return}setPdfjs(library);setDocument(doc);setPage(Math.min(doc.numPages,Math.max(1,position.page||1)));const entries=await doc.getOutline();const flat:{title:string;page:number;depth:number}[]=[];const walk=async(nodes:typeof entries,depth:number)=>{for(const node of nodes||[]){let target=1;try{const dest=typeof node.dest==='string'?await doc.getDestination(node.dest):node.dest;if(dest?.[0])target=await doc.getPageIndex(dest[0])+1}catch{}flat.push({title:node.title,page:target,depth});if(node.items?.length)await walk(node.items,depth+1)}};await walk(entries,0);setOutline(flat)}catch{if(!cancelled)setError('Não foi possível abrir este PDF.')}})();return()=>{cancelled=true;if(loadingTask)void loadingTask.destroy()}},[item.id,reloadNotes]);
  const savePage=async(next:number)=>{const safe=Math.min(max,Math.max(1,next));setPage(safe);try{await fetch(`/api/pdf/${item.id}/progress`,{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({page:safe})})}catch{setError('Não foi possível salvar o progresso.')}};
  const addAnnotation=async()=>{const response=await fetch(`/api/pdf/${item.id}/annotations`,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({page,kind,text,color:kind==='highlight'?'yellow':''})});if(!response.ok){setError('Não foi possível salvar a anotação.');return}setText('');await reloadNotes()};
  const searchPDF=async(event:FormEvent)=>{event.preventDefault();if(!document||!query.trim())return;setSearching(true);setResults([]);const matches:{page:number;snippet:string}[]=[];const needle=query.trim().toLocaleLowerCase();try{for(let number=1;number<=document.numPages;number++){const content=await(await document.getPage(number)).getTextContent();const glyphs=content.items as unknown as Partial<PDFTextGlyph>[];const full=glyphs.filter((entry):entry is PDFTextGlyph=>typeof entry.str==='string').map(entry=>entry.str).join(' ');const index=full.toLocaleLowerCase().indexOf(needle);if(index>=0)matches.push({page:number,snippet:full.slice(Math.max(0,index-55),Math.min(full.length,index+needle.length+85))});if(number%20===0)setResults([...matches])}setResults(matches)}catch{setError('A busca neste PDF falhou.')}finally{setSearching(false)}};
  const selectedText=()=>{const selection=window.getSelection()?.toString().trim();if(selection){setKind('highlight');setText(selection.slice(0,2000))}};
  return <div className="pdf-backdrop"><section className="pdf-reader" role="dialog" aria-modal="true" aria-label={`Leitor PDF: ${item.name}`}><header className="pdf-toolbar"><div><strong>{item.name}</strong><small>{document?`${document.numPages} páginas`:'Carregando PDF…'}</small></div><div className="pdf-page-controls"><button onClick={()=>void savePage(page-1)} aria-label="Página anterior">‹</button><label>Página <input type="number" min="1" max={max} value={page} onChange={e=>void savePage(Number(e.target.value)||1)}/> de {max}</label><button onClick={()=>void savePage(page+1)} aria-label="Próxima página">›</button><button className="modal-close" onClick={onClose} aria-label="Fechar">×</button></div></header><div className="pdf-main"><aside className="pdf-sidebar"><form onSubmit={searchPDF}><label htmlFor="pdf-search">Buscar no documento</label><div><input id="pdf-search" value={query} onChange={e=>setQuery(e.target.value)} placeholder="Digite para buscar"/><button disabled={searching||!document}>{searching?'…':'Buscar'}</button></div></form>{results.length>0&&<section><h3>Resultados ({results.length})</h3><ul className="pdf-search-results">{results.map((result,index)=><li key={`${result.page}-${index}`}><button onClick={()=>void savePage(result.page)}>p. {result.page}</button><span>{result.snippet}</span></li>)}</ul></section>}<section><h3>Índice</h3>{outline.length?<ul className="pdf-outline">{outline.map((entry,index)=><li key={`${entry.title}-${index}`} style={{paddingLeft:8+entry.depth*12}}><button onClick={()=>void savePage(entry.page)}>{entry.title}</button><small>{entry.page}</small></li>)}</ul>:<p className="pdf-muted">Sem índice incorporado.</p>}</section></aside><div className="pdf-page-scroll" onMouseUp={selectedText}><div className="pdf-page-canvas"><canvas ref={canvasRef}/><div className="pdf-text-layer">{pageText.map((entry,index)=>{const highlighted=annotations.some(note=>note.page===page&&note.kind==='highlight'&&note.text&&entry.text.toLocaleLowerCase().includes(note.text.toLocaleLowerCase()));return <span key={index} className={highlighted?'pdf-text-highlight':''} style={{left:entry.left,top:entry.top,width:entry.width,height:entry.height,fontSize:entry.height}}>{entry.text}</span>})}</div></div></div></div><DismissibleError message={error} onDismiss={()=>setError('')} className="inline-error" /><footer className="pdf-notes"><div><label htmlFor="annotation-kind">Adicionar</label><select id="annotation-kind" value={kind} onChange={e=>setKind(e.target.value)}><option value="bookmark">Marcador</option><option value="highlight">Destaque da seleção</option><option value="note">Anotação</option></select><input placeholder="Selecione texto ou digite nota" value={text} onChange={e=>setText(e.target.value)}/><button onClick={()=>void addAnnotation()} disabled={!document}>Salvar na pág. {page}</button></div><ul>{annotations.map(note=><li key={note.id}><button onClick={()=>void savePage(note.page)}>p. {note.page}</button><span>{note.kind==='bookmark'?'Marcador':note.kind==='highlight'?'Destaque':'Anotação'}{note.text?`: ${note.text}`:''}</span><button aria-label="Remover anotação" onClick={async()=>{await fetch(`/api/pdf/${item.id}/annotations/${note.id}`,{method:'DELETE'});await reloadNotes()}}>×</button></li>)}</ul></footer></section></div>
}
