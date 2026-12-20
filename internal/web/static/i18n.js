// Lightweight client-side i18n for Platen. No framework, no build step.

export const SUPPORTED_LOCALES = [
  { code: 'en', label: 'EN', name: 'English' },
  { code: 'es', label: 'ES', name: 'Español' },
];

export const TRANSLATIONS = {
  en: {
    // Chrome & navigation
    'skip.content': 'Skip to content',
    'brand.home': 'Platen home',
    'nav.sections': 'Sections',
    'nav.home': 'Home',
    'nav.print': 'Print',
    'nav.scan': 'Scan',
    'nav.activity': 'Activity',
    'top.connect': 'Connect',
    'top.connect.title': 'Connect an AI agent or a script',
    'top.theme': 'Theme',
    'top.theme.title': 'Switch between light and dark',
    'top.lang': 'Language',

    // Views / titles
    'title.home': 'Platen',
    'title.print': 'Print · Platen',
    'title.scan': 'Scan · Platen',
    'title.activity': 'Activity · Platen',

    // Home
    'home.title': 'Devices',
    'home.lede': 'Your printer and scanner, ready for people, programs and AI agents.',
    'home.recent': 'Recent',
    'home.allActivity': 'All activity',
    'home.noDevices': 'No printer or scanner is configured yet. Add them to platen.yaml and restart.',
    'home.noRecent': 'Nothing yet. Print or scan something.',

    // Device states
    'state.idle': 'Ready',
    'state.processing': 'Printing',
    'state.stopped': 'Stopped',
    'state.completed': 'Done',
    'state.pending': 'Waiting',
    'state.held': 'On hold',
    'state.canceled': 'Cancelled',
    'state.aborted': 'Failed',
    'state.unknown': 'Unknown',
    'state.offline': 'Offline',

    // Printer card
    'printer.defaultName': 'Printer',
    'printer.raw': 'Raw {language} printer',
    'printer.notReachable': 'Not reachable',
    'printer.noAnswer': 'The printer did not answer.',
    'printer.inkLevels': 'Ink levels',
    'printer.inkUnknown': 'unknown',
    'printer.paper': 'Paper',
    'printer.queue': 'Queue',
    'printer.twoSided': 'Two-sided',
    'printer.print': 'Print',
    'printer.findIt': 'Find it',
    'printer.findIt.title': 'Make the printer flash, to see which one it is',
    'printer.flashing': '{name} is flashing.',
    'printer.testPage': 'Print a test page',
    'printer.testPage.title': 'One sheet with nozzle patterns, colour bars and alignment lines; broken lines mean the heads need cleaning',
    'printer.testPageSent': 'Test page sent to {name}.',
    'printer.maintenance': "Printer's maintenance page",
    'printer.maintenance.title': "Head cleaning and alignment are started on the printer's own web page",

    // Scanner card
    'scanner.defaultName': 'Scanner',
    'scanner.notReachable': 'Not reachable',
    'scanner.noAnswer': 'The scanner did not answer.',
    'scanner.scanning': 'Scanning',
    'scanner.ready': 'Ready',
    'scanner.glass': 'Glass',
    'scanner.upTo': 'Up to',
    'scanner.dpiValue': '{dpi} dpi',
    'scanner.feeder': 'Document feeder',
    'scanner.scan': 'Scan',
    'scanner.unavailable': 'The scanner is not reachable',

    // Paperless card
    'paperless.ready': 'Scans can be filed with one tap',
    'paperless.connected': 'Connected',
    'paperless.tagsCount': 'tags',
    'paperless.correspondentsCount': 'correspondents',
    'paperless.open': 'Open Paperless',

    // Print view
    'print.title': 'Print',
    'print.lede': "PDF, pictures and text. Platen converts what the printer can't read by itself.",
    'print.tab.file': 'File',
    'print.tab.url': 'Web address',
    'print.tab.paperless': 'Paperless',
    'print.tab.text': 'Text',
    'print.drop.title': 'Drop a file here',
    'print.drop.hint': 'or tap to choose. You can also paste a picture.',
    'print.drop.selectedHint': '{size} · tap to choose another',
    'print.url.label': 'Address of a PDF or picture',
    'print.url.placeholder': 'https://example.com/document.pdf',
    'print.pl.label': 'Find a document in Paperless',
    'print.pl.placeholder': 'invoice, contract, 2026…',
    'print.pl.empty': 'Nothing found.',
    'print.text.label': 'Text to print',
    'print.text.placeholder': 'A note, a list, a label…',
    'print.printer': 'Printer',
    'print.printer.offline': ' (offline)',
    'print.copies': 'Copies',
    'print.copies.fewer': 'Fewer copies',
    'print.copies.more': 'More copies',
    'print.sides': 'Sides',
    'print.sides.one': 'One',
    'print.sides.both': 'Both',
    'print.sides.short': 'Both, flip up',
    'print.sides.short.title': 'Flip on the short edge (for landscape pages)',
    'print.color': 'Colour',
    'print.color.auto': 'Auto',
    'print.color.color': 'Colour',
    'print.color.mono': 'Black',
    'print.quality': 'Quality',
    'print.quality.draft': 'Draft',
    'print.quality.normal': 'Normal',
    'print.quality.high': 'High',
    'print.paper': 'Paper',
    'print.paper.loaded': 'Loaded ({media})',
    'print.paper.default': 'What the printer has loaded',
    'print.pages': 'Pages',
    'print.pages.placeholder': 'all, or 1-3,5',
    'print.summary.empty': 'Choose something to print.',
    'print.summary.checking': 'Checking the document…',
    'print.summary.on': ' on ',
    'print.summary.of': ' of {media}',
    'print.summary.docPages': ' (of {n} in the document)',
    'print.summary.raster': '. Platen converts it for this printer.',
    'print.button': 'Print',
    'print.confirm.title': 'Use this much paper?',
    'print.confirm.text': 'This job takes {sheets} of paper ({pages}, {copies}).',
    'print.confirm.ok': 'Print {sheets}',
    'print.refreshError': 'The print was sent, but activity could not be refreshed. Check Activity before printing again.',

    // Media labels
    'media.letter': 'Letter',
    'media.legal': 'Legal',
    'media.photo4x6': 'Photo 10×15 (4×6 in)',
    'media.photo5x7': 'Photo 13×18 (5×7 in)',

    // Scan view
    'scan.title': 'Scan',
    'scan.lede': 'Put the page on the glass. Add pages one by one, then save, file or copy.',
    'scan.empty': 'Nothing scanned yet',
    'scan.imgAlt': 'Scanned page',
    'scan.pagesAria': 'Pages',
    'scan.scanner': 'Scanner',
    'scan.color': 'Colour',
    'scan.color.color': 'Colour',
    'scan.color.gray': 'Gray',
    'scan.detail': 'Detail',
    'scan.source': 'Paper from',
    'scan.source.flatbed': 'Glass',
    'scan.source.feeder': 'Feeder',
    'scan.sides': 'Sides',
    'scan.sides.one': 'One',
    'scan.sides.two': 'Both',
    'scan.blank': 'Blank pages',
    'scan.blank.skip': 'Skip blank pages',
    'scan.blank.title': 'Leave out pages with almost nothing on them',
    'scan.skipped.one': '1 blank page skipped.',
    'scan.skipped.many': '{n} blank pages skipped.',
    'scan.dpi.150': 'Fast',
    'scan.dpi.150.title': '150 dpi: fast, small files',
    'scan.dpi.300': 'Document',
    'scan.dpi.300.title': '300 dpi: documents',
    'scan.dpi.600': 'Fine',
    'scan.dpi.600.title': '600 dpi: photos and small print',
    'scan.area': 'Area',
    'scan.area.letter': 'Letter',
    'scan.area.4x6': 'Photo 10×15',
    'scan.area.full': 'Whole glass',
    'scan.docTitle': 'Title',
    'scan.docTitle.placeholder': 'Electricity bill, September',
    'scan.button': 'Scan',
    'scan.addPage': 'Add a page',
    'scan.savePdf': 'Save PDF',
    'scan.sendPaperless': 'Send to Paperless',
    'scan.printCopy': 'Print a copy',
    'scan.startOver': 'Start over',
    'scan.pageN': 'Page {n}',
    'scan.moveEarlier': 'Move earlier',
    'scan.removePage': 'Remove this page',
    'scan.moveLater': 'Move later',
    'scan.untitled': 'Untitled scan',
    'scan.filed': 'Filed in Paperless. ',
    'scan.refused': 'Paperless refused it: {message} ',
    'scan.importing': 'Paperless is importing it… ',
    'scan.openDoc': 'Open the document',
    'scan.filedToast': 'Filed in Paperless.',
    'scan.open': 'Open',
    'scan.importPending': 'Paperless did not confirm the import yet.',
    'scan.copyConfirm.text': 'The copy takes {sheets} of paper.',
    'scan.copyConfirm.ok': 'Print',
    'scan.idCard': 'ID card',
    'scan.idCard.toggle': 'Copy an ID card',
    'scan.idCard.title': 'Scan both sides of a card and print them on one sheet at actual size',
    'scan.idCard.front': 'Place the card face down in the top-left corner of the glass, then scan the front.',
    'scan.idCard.back': 'Turn the card over, keep it in the top-left corner, then scan the back.',
    'scan.idCard.ready': 'Both sides are scanned. The copy prints them on one sheet, at actual size.',
    'scan.idCard.tooMany': 'An ID card copy takes exactly two pages, the front and the back. Remove the others.',
    'scan.idCard.print': 'Print the ID card copy',
    'scan.copySides': 'Copy on',
    'scan.copySides.one': 'One side',
    'scan.copySides.two': 'Both sides',
    'scan.copySides.printer': "The copy is one-sided: the printer can't print on both sides.",
    'scan.copySides.skipped': 'The copy is one-sided: blank pages were left out, so fronts and backs no longer pair up.',
    'scan.copySides.odd': "The copy is one-sided: the scan has an odd number of pages, so fronts and backs don't pair up.",

    // Activity view
    'activity.title': 'Activity',
    'activity.lede': 'What was printed and scanned, by people and by agents.',
    'activity.jobs': 'Print jobs',
    'activity.scans': 'Scans',
    'scan.rotateLeft': 'Rotate left',
    'scan.rotateRight': 'Rotate right',
    'scan.enhanceHint': 'Stretch a faint page to black and white',
    'scan.enhance': 'Enhance',
    'scan.brightness': 'Brightness',
    'scan.contrast': 'Contrast',
    'scan.reset': 'Reset',
    'scan.crop': 'Crop',
    'scan.cropHint': 'Choose the part of the page to keep',
    'scan.cropHelp': 'Drag over the page to choose what to keep.',
    'scan.cropWhole': 'Whole page',
    'scan.cropCancel': 'Cancel',
    'scan.cropApply': 'Crop',
    'scan.cropLoadError': 'The scanned page could not be loaded.',
    'scan.trim': 'Trim',
    'scan.trimHint': 'Cut the scanner background around the page',
    'scan.straighten': 'Straighten',
    'scan.straightenHint': 'Straighten a crooked page',
    'activity.queueTitle': 'Waiting at the printers',
    'activity.privateJob': 'Private job',
    'activity.queueError': '{printer}: the queue could not be read ({error})',
    'activity.queueEmpty': 'Nothing is waiting at the printers.',
    'activity.noJobs': 'No print jobs yet.',
    'activity.noScans': 'No scans yet.',
    'activity.cancel': 'Cancel',
    'activity.notFiled': 'Not filed',
    'activity.filing': 'Filing',
    'activity.open': 'Open',

    // Dialogs
    'dlg.confirm.title': 'Print this?',
    'dlg.confirm.cancel': 'Cancel',
    'dlg.confirm.ok': 'Print',
    'dlg.file.title': 'Send to Paperless',
    'dlg.file.docTitle': 'Title',
    'dlg.file.tags': 'Tags',
    'dlg.file.tags.placeholder': 'bills, house (comma separated)',
    'dlg.file.from': 'From',
    'dlg.file.from.placeholder': 'Who sent it',
    'dlg.file.kind': 'Kind',
    'dlg.file.kind.placeholder': 'Invoice, contract, letter…',
    'dlg.file.date': 'Document date',
    'dlg.file.cancel': 'Cancel',
    'dlg.file.send': 'Send',
    'dlg.connect.title': 'Connect',
    'dlg.connect.lede': 'Everything this page does is available to AI agents and scripts.',
    'dlg.connect.trusted': 'This device is on a trusted network, so it needs no token. Agents and scripts on other networks do.',
    'dlg.connect.mcpTitle': 'AI agents (MCP)',
    'dlg.connect.mcpDesc': 'Platen is an MCP server. Point your client at this address:',
    'dlg.connect.claude': 'With Claude Code:',
    'dlg.connect.restTitle': 'Scripts (REST API)',
    'dlg.connect.openapi': 'OpenAPI description',
    'dlg.connect.done': 'Done',
    'dlg.login.title': 'Access token',
    'dlg.login.desc': 'This Platen is protected. Enter one of the tokens from its configuration.',
    'dlg.login.token': 'Token',
    'dlg.login.continue': 'Continue',
    'dlg.login.invalid': 'That token is not valid.',

    // Time & units
    'time.justNow': 'just now',
    'time.minAgo': '{n} min ago',
    'time.hAgo': '{n} h ago',
    'unit.page.one': 'page',
    'unit.page.many': 'pages',
    'unit.sheet.one': 'sheet',
    'unit.sheet.many': 'sheets',
    'unit.copy.one': 'copy',
    'unit.copy.many': 'copies',
  },

  es: {
    // Chrome & navigation
    'skip.content': 'Saltar al contenido',
    'brand.home': 'Inicio de Platen',
    'nav.sections': 'Secciones',
    'nav.home': 'Inicio',
    'nav.print': 'Imprimir',
    'nav.scan': 'Escanear',
    'nav.activity': 'Actividad',
    'top.connect': 'Conectar',
    'top.connect.title': 'Conectar un agente de IA o un script',
    'top.theme': 'Tema',
    'top.theme.title': 'Cambiar entre tema claro y oscuro',
    'top.lang': 'Idioma',

    // Views / titles
    'title.home': 'Platen',
    'title.print': 'Imprimir · Platen',
    'title.scan': 'Escanear · Platen',
    'title.activity': 'Actividad · Platen',

    // Home
    'home.title': 'Dispositivos',
    'home.lede': 'Tu impresora y escáner, listos para personas, programas y agentes de IA.',
    'home.recent': 'Reciente',
    'home.allActivity': 'Toda la actividad',
    'home.noDevices': 'Todavía no hay ninguna impresora o escáner configurado. Añádelos a platen.yaml y reinicia.',
    'home.noRecent': 'Nada todavía. Imprime o escanea algo.',

    // Device states
    'state.idle': 'Lista',
    'state.processing': 'Imprimiendo',
    'state.stopped': 'Detenida',
    'state.completed': 'Completado',
    'state.pending': 'En espera',
    'state.held': 'En pausa',
    'state.canceled': 'Cancelado',
    'state.aborted': 'Error',
    'state.unknown': 'Desconocido',
    'state.offline': 'Sin conexión',

    // Printer card
    'printer.defaultName': 'Impresora',
    'printer.raw': 'Impresora {language} directa',
    'printer.notReachable': 'No accesible',
    'printer.noAnswer': 'La impresora no respondió.',
    'printer.inkLevels': 'Niveles de tinta',
    'printer.inkUnknown': 'desconocido',
    'printer.paper': 'Papel',
    'printer.queue': 'Cola',
    'printer.twoSided': 'Doble cara',
    'printer.print': 'Imprimir',
    'printer.findIt': 'Localizar',
    'printer.findIt.title': 'Hacer que la impresora parpadee para identificarla',
    'printer.flashing': '{name} está parpadeando.',
    'printer.testPage': 'Imprimir una página de prueba',
    'printer.testPage.title': 'Una hoja con patrones de inyectores, barras de color y líneas de alineación; las líneas cortadas indican que hay que limpiar los cabezales',
    'printer.testPageSent': 'Página de prueba enviada a {name}.',
    'printer.maintenance': 'Página de mantenimiento de la impresora',
    'printer.maintenance.title': 'La limpieza y la alineación de los cabezales se inician en la página web de la propia impresora',

    // Scanner card
    'scanner.defaultName': 'Escáner',
    'scanner.notReachable': 'No accesible',
    'scanner.noAnswer': 'El escáner no respondió.',
    'scanner.scanning': 'Escaneando',
    'scanner.ready': 'Listo',
    'scanner.glass': 'Cristal',
    'scanner.upTo': 'Hasta',
    'scanner.dpiValue': '{dpi} ppp',
    'scanner.feeder': 'Alimentador de documentos',
    'scanner.scan': 'Escanear',
    'scanner.unavailable': 'El escáner no está accesible',

    // Paperless card
    'paperless.ready': 'Los escaneos se pueden archivar con un toque',
    'paperless.connected': 'Conectado',
    'paperless.tagsCount': 'etiquetas',
    'paperless.correspondentsCount': 'remitentes',
    'paperless.open': 'Abrir Paperless',

    // Print view
    'print.title': 'Imprimir',
    'print.lede': 'PDF, imágenes y texto. Platen convierte lo que la impresora no puede leer por sí sola.',
    'print.tab.file': 'Archivo',
    'print.tab.url': 'Dirección web',
    'print.tab.paperless': 'Paperless',
    'print.tab.text': 'Texto',
    'print.drop.title': 'Suelta un archivo aquí',
    'print.drop.hint': 'o pulsa para elegir. También puedes pegar una imagen.',
    'print.drop.selectedHint': '{size} · pulsa para elegir otro',
    'print.url.label': 'Dirección de un PDF o imagen',
    'print.url.placeholder': 'https://ejemplo.com/documento.pdf',
    'print.pl.label': 'Buscar un documento en Paperless',
    'print.pl.placeholder': 'factura, contrato, 2026…',
    'print.pl.empty': 'No se encontró nada.',
    'print.text.label': 'Texto para imprimir',
    'print.text.placeholder': 'Una nota, una lista, una etiqueta…',
    'print.printer': 'Impresora',
    'print.printer.offline': ' (sin conexión)',
    'print.copies': 'Copias',
    'print.copies.fewer': 'Menos copias',
    'print.copies.more': 'Más copias',
    'print.sides': 'Caras',
    'print.sides.one': 'Una',
    'print.sides.both': 'Doble',
    'print.sides.short': 'Borde corto',
    'print.sides.short.title': 'Voltear por el borde corto (para páginas horizontales)',
    'print.color': 'Color',
    'print.color.auto': 'Auto',
    'print.color.color': 'Color',
    'print.color.mono': 'Negro',
    'print.quality': 'Calidad',
    'print.quality.draft': 'Borrador',
    'print.quality.normal': 'Normal',
    'print.quality.high': 'Alta',
    'print.paper': 'Papel',
    'print.paper.loaded': 'Cargado ({media})',
    'print.paper.default': 'El papel cargado en la impresora',
    'print.pages': 'Páginas',
    'print.pages.placeholder': 'todas, o 1-3,5',
    'print.summary.empty': 'Elige algo para imprimir.',
    'print.summary.checking': 'Comprobando el documento…',
    'print.summary.on': ' en ',
    'print.summary.of': ' de {media}',
    'print.summary.docPages': ' (de {n} en el documento)',
    'print.summary.raster': '. Platen lo convierte para esta impresora.',
    'print.button': 'Imprimir',
    'print.confirm.title': '¿Usar tanto papel?',
    'print.confirm.text': 'Este trabajo usa {sheets} de papel ({pages}, {copies}).',
    'print.confirm.ok': 'Imprimir {sheets}',
    'print.refreshError': 'La impresión se envió, pero no se pudo actualizar la actividad. Comprueba Actividad antes de volver a imprimir.',

    // Media labels
    'media.letter': 'Carta',
    'media.legal': 'Oficio',
    'media.photo4x6': 'Foto 10×15 (4×6 pulg.)',
    'media.photo5x7': 'Foto 13×18 (5×7 pulg.)',

    // Scan view
    'scan.title': 'Escanear',
    'scan.lede': 'Coloca la página en el cristal. Añade páginas una a una y luego guarda, archiva o copia.',
    'scan.empty': 'Nada escaneado todavía',
    'scan.imgAlt': 'Página escaneada',
    'scan.pagesAria': 'Páginas',
    'scan.scanner': 'Escáner',
    'scan.color': 'Color',
    'scan.color.color': 'Color',
    'scan.color.gray': 'Gris',
    'scan.detail': 'Detalle',
    'scan.source': 'Papel desde',
    'scan.source.flatbed': 'Cristal',
    'scan.source.feeder': 'Alimentador',
    'scan.sides': 'Caras',
    'scan.sides.one': 'Una',
    'scan.sides.two': 'Ambas',
    'scan.blank': 'Páginas en blanco',
    'scan.blank.skip': 'Omitir páginas en blanco',
    'scan.blank.title': 'Deja fuera las páginas casi vacías',
    'scan.skipped.one': '1 página en blanco omitida.',
    'scan.skipped.many': '{n} páginas en blanco omitidas.',
    'scan.dpi.150': 'Rápido',
    'scan.dpi.150.title': '150 ppp: rápido, archivos pequeños',
    'scan.dpi.300': 'Documento',
    'scan.dpi.300.title': '300 ppp: documentos',
    'scan.dpi.600': 'Fino',
    'scan.dpi.600.title': '600 ppp: fotos y letra pequeña',
    'scan.area': 'Área',
    'scan.area.letter': 'Carta',
    'scan.area.4x6': 'Foto 10×15',
    'scan.area.full': 'Todo el cristal',
    'scan.docTitle': 'Título',
    'scan.docTitle.placeholder': 'Factura de la luz, septiembre',
    'scan.button': 'Escanear',
    'scan.addPage': 'Añadir página',
    'scan.savePdf': 'Guardar PDF',
    'scan.sendPaperless': 'Enviar a Paperless',
    'scan.printCopy': 'Imprimir una copia',
    'scan.startOver': 'Empezar de nuevo',
    'scan.pageN': 'Página {n}',
    'scan.moveEarlier': 'Mover antes',
    'scan.removePage': 'Eliminar esta página',
    'scan.moveLater': 'Mover después',
    'scan.untitled': 'Escaneo sin título',
    'scan.filed': 'Archivado en Paperless. ',
    'scan.refused': 'Paperless lo rechazó: {message} ',
    'scan.importing': 'Paperless lo está importando… ',
    'scan.openDoc': 'Abrir el documento',
    'scan.filedToast': 'Archivado en Paperless.',
    'scan.open': 'Abrir',
    'scan.importPending': 'Paperless aún no ha confirmado la importación.',
    'scan.copyConfirm.text': 'La copia usa {sheets} de papel.',
    'scan.copyConfirm.ok': 'Imprimir',
    'scan.idCard': 'Documento de identidad',
    'scan.idCard.toggle': 'Copiar un documento de identidad',
    'scan.idCard.title': 'Escanea las dos caras de una tarjeta e imprímelas en una hoja a tamaño real',
    'scan.idCard.front': 'Coloca la tarjeta boca abajo en la esquina superior izquierda del cristal y escanea el anverso.',
    'scan.idCard.back': 'Dale la vuelta a la tarjeta, mantenla en la esquina superior izquierda y escanea el reverso.',
    'scan.idCard.ready': 'Las dos caras están escaneadas. La copia las imprime en una hoja, a tamaño real.',
    'scan.idCard.tooMany': 'Una copia de documento de identidad usa exactamente dos páginas, el anverso y el reverso. Quita las demás.',
    'scan.idCard.print': 'Imprimir la copia del documento',
    'scan.copySides': 'Copiar a',
    'scan.copySides.one': 'Una cara',
    'scan.copySides.two': 'Doble cara',
    'scan.copySides.printer': 'La copia es a una cara: la impresora no imprime a doble cara.',
    'scan.copySides.skipped': 'La copia es a una cara: se omitieron páginas en blanco, así que anversos y reversos ya no coinciden.',
    'scan.copySides.odd': 'La copia es a una cara: el escaneo tiene un número impar de páginas, así que anversos y reversos no coinciden.',

    // Activity view
    'activity.title': 'Actividad',
    'activity.lede': 'Lo que se ha impreso y escaneado, por personas y por agentes.',
    'activity.jobs': 'Trabajos de impresión',
    'activity.scans': 'Escaneos',
    'scan.rotateLeft': 'Girar a la izquierda',
    'scan.rotateRight': 'Girar a la derecha',
    'scan.enhanceHint': 'Ampliar el rango de tonos de una página tenue del negro al blanco',
    'scan.enhance': 'Mejorar',
    'scan.brightness': 'Brillo',
    'scan.contrast': 'Contraste',
    'scan.reset': 'Restablecer',
    'scan.crop': 'Recortar',
    'scan.cropHint': 'Elegir la parte de la página que se conserva',
    'scan.cropHelp': 'Arrastra sobre la página para elegir qué conservar.',
    'scan.cropWhole': 'Página entera',
    'scan.cropCancel': 'Cancelar',
    'scan.cropApply': 'Recortar',
    'scan.cropLoadError': 'No se pudo cargar la página escaneada.',
    'scan.trim': 'Ajustar bordes',
    'scan.trimHint': 'Quitar el fondo del escáner alrededor de la página',
    'scan.straighten': 'Enderezar',
    'scan.straightenHint': 'Enderezar una página torcida',
    'activity.queueTitle': 'En cola en las impresoras',
    'activity.privateJob': 'Trabajo privado',
    'activity.queueError': '{printer}: no se pudo leer la cola ({error})',
    'activity.queueEmpty': 'No hay trabajos en cola en las impresoras.',
    'activity.noJobs': 'Todavía no hay trabajos de impresión.',
    'activity.noScans': 'Todavía no hay escaneos.',
    'activity.cancel': 'Cancelar',
    'activity.notFiled': 'No archivado',
    'activity.filing': 'Archivando',
    'activity.open': 'Abrir',

    // Dialogs
    'dlg.confirm.title': '¿Imprimir esto?',
    'dlg.confirm.cancel': 'Cancelar',
    'dlg.confirm.ok': 'Imprimir',
    'dlg.file.title': 'Enviar a Paperless',
    'dlg.file.docTitle': 'Título',
    'dlg.file.tags': 'Etiquetas',
    'dlg.file.tags.placeholder': 'facturas, casa (separadas por comas)',
    'dlg.file.from': 'Remitente',
    'dlg.file.from.placeholder': 'Quién lo envió',
    'dlg.file.kind': 'Tipo',
    'dlg.file.kind.placeholder': 'Factura, contrato, carta…',
    'dlg.file.date': 'Fecha del documento',
    'dlg.file.cancel': 'Cancelar',
    'dlg.file.send': 'Enviar',
    'dlg.connect.title': 'Conectar',
    'dlg.connect.lede': 'Todo lo que hace esta página está disponible para agentes de IA y scripts.',
    'dlg.connect.trusted': 'Este dispositivo está en una red de confianza, por lo que no necesita token. Los agentes y scripts en otras redes sí.',
    'dlg.connect.mcpTitle': 'Agentes de IA (MCP)',
    'dlg.connect.mcpDesc': 'Platen es un servidor MCP. Apunta tu cliente a esta dirección:',
    'dlg.connect.claude': 'Con Claude Code:',
    'dlg.connect.restTitle': 'Scripts (API REST)',
    'dlg.connect.openapi': 'Descripción OpenAPI',
    'dlg.connect.done': 'Listo',
    'dlg.login.title': 'Token de acceso',
    'dlg.login.desc': 'Este Platen está protegido. Introduce uno de los tokens de su configuración.',
    'dlg.login.token': 'Token',
    'dlg.login.continue': 'Continuar',
    'dlg.login.invalid': 'Ese token no es válido.',

    // Time & units
    'time.justNow': 'ahora mismo',
    'time.minAgo': 'hace {n} min',
    'time.hAgo': 'hace {n} h',
    'unit.page.one': 'página',
    'unit.page.many': 'páginas',
    'unit.sheet.one': 'hoja',
    'unit.sheet.many': 'hojas',
    'unit.copy.one': 'copia',
    'unit.copy.many': 'copias',
  },
};

function isSupported(code) {
  return SUPPORTED_LOCALES.some((l) => l.code === code);
}

export function detectLocale() {
  if (typeof localStorage !== 'undefined') {
    const saved = localStorage.getItem('platen-lang');
    if (saved && isSupported(saved)) return saved;
  }
  if (typeof navigator !== 'undefined') {
    const langs = navigator.languages?.length ? navigator.languages : [navigator.language];
    for (const raw of langs) {
      if (!raw) continue;
      const base = raw.toLowerCase().split('-')[0];
      if (isSupported(base)) return base;
    }
  }
  return 'en';
}

let currentLocale = detectLocale();

export function getLocale() {
  return currentLocale;
}

export function setLocale(code) {
  currentLocale = isSupported(code) ? code : 'en';
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('platen-lang', currentLocale);
  }
  if (typeof document !== 'undefined') {
    document.documentElement.lang = currentLocale;
  }
  return currentLocale;
}

export function t(key, vars = {}) {
  const dict = TRANSLATIONS[currentLocale] || TRANSLATIONS.en;
  let str = dict[key] ?? TRANSLATIONS.en[key] ?? key;
  for (const [k, v] of Object.entries(vars)) {
    str = str.replaceAll(`{${k}}`, () => String(v));
  }
  return str;
}

export function tp(n, oneKey, manyKey) {
  return `${n} ${t(n === 1 ? oneKey : manyKey)}`;
}

export function applyTranslations(root = document) {
  for (const el of root.querySelectorAll('[data-i18n]')) {
    el.textContent = t(el.dataset.i18n);
  }
  for (const el of root.querySelectorAll('[data-i18n-placeholder]')) {
    el.placeholder = t(el.dataset.i18nPlaceholder);
  }
  for (const el of root.querySelectorAll('[data-i18n-title]')) {
    el.title = t(el.dataset.i18nTitle);
  }
  for (const el of root.querySelectorAll('[data-i18n-aria-label]')) {
    el.setAttribute('aria-label', t(el.dataset.i18nAriaLabel));
  }
  for (const el of root.querySelectorAll('[data-i18n-alt]')) {
    el.alt = t(el.dataset.i18nAlt);
  }
}
